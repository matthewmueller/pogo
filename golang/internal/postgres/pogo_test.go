package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/matryer/is"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/agent"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/blog"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/card"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/cardlabel"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/convo"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/cron"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/exercise"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/framegoto"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/host"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/input"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/label"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/lane"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/measurement"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/member"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/memberproject"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/org"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/profile"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/project"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/report"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/reporthistory"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/session"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/standup"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/task"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/team"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/teammate"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/variable"
)

// testDB is a connection to the test database that records its queries
type testDB struct {
	*pgxpool.Pool
	queries []string
	batches int
	before  func(sql string) // runs before each query, when set
}

var _ pgx.QueryTracer = (*testDB)(nil)

func (db *testDB) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	db.queries = append(db.queries, data.SQL)
	if db.before != nil {
		db.before(data.SQL)
	}
	return ctx
}

func (db *testDB) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {
}

var _ pgx.BatchTracer = (*testDB)(nil)

func (db *testDB) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	db.batches++
	return ctx
}

func (db *testDB) TraceBatchQuery(_ context.Context, _ *pgx.Conn, data pgx.TraceBatchQueryData) {
	db.queries = append(db.queries, data.SQL)
}

func (db *testDB) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData) {
}

func getUrl() (string, error) {
	url, ok := os.LookupEnv("TEST_POSTGRES_URL")
	if !ok {
		return "", errors.New("TEST_POSTGRES_URL not set")
	}
	return url, nil
}

// connect to the test database and truncate the tables
func connect(t testing.TB, tables ...string) *testDB {
	t.Helper()
	is := is.New(t)
	url, err := getUrl()
	is.NoErr(err)
	// tests share the database, so hold a lock to run one at a time across
	// processes (e.g. the editor and the terminal). Closing releases it.
	lock, err := pgx.Connect(t.Context(), url)
	is.NoErr(err)
	_, err = lock.Exec(t.Context(), `SELECT pg_advisory_lock(7461)`)
	is.NoErr(err)
	t.Cleanup(func() { lock.Close(context.Background()) })
	config, err := pgxpool.ParseConfig(url)
	is.NoErr(err)
	db := &testDB{}
	config.ConnConfig.Tracer = db
	db.Pool, err = pgxpool.NewWithConfig(t.Context(), config)
	is.NoErr(err)
	t.Cleanup(db.Close)
	for _, table := range tables {
		_, err := db.Exec(t.Context(), `TRUNCATE `+table+` RESTART IDENTITY CASCADE`)
		is.NoErr(err)
	}
	db.queries, db.batches = nil, 0
	return db
}

func TestCreate(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	row, err := team.Create(t.Context(), db, team.New().
		Token(10).
		TeamName("jack").
		Scope([]string{"chat", "bot"}).
		Email("jack@example.com").
		NullableStripeID(nil),
	)
	is.NoErr(err)
	is.Equal(row.ID, 1)
	is.Equal(row.Token, 10)
	is.Equal(row.TeamName, "jack")
	is.Equal(row.Scope, []string{"chat", "bot"})
	is.Equal(*row.Email, "jack@example.com")
	is.Equal(row.StripeID, nil)
	// defaults
	is.Equal(row.Active, true)
	is.Equal(row.FreeTeammates, 4)
	is.Equal(row.CostPerUser, 1)
}

func TestCreateDefaultValues(t *testing.T) {
	is := is.New(t)
	db := connect(t, "frame_gotos")
	frameGoto, err := framegoto.Create(t.Context(), db, framegoto.New())
	is.NoErr(err)
	is.Equal(frameGoto.ID, 1)
}

func TestCreateUniqueViolation(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	_, err := team.Create(t.Context(), db, team.New().Token(10).TeamName("jack"))
	is.NoErr(err)
	_, err = team.Create(t.Context(), db, team.New().Token(10).TeamName("jill"))
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	is.True(ok)
	is.Equal(pgErr.Code, "23505")
}

func TestCreateMany(t *testing.T) {
	is := is.New(t)
	db := connect(t, "crons")
	crons, err := cron.CreateMany(t.Context(), db,
		cron.New().Job("standup").Frequency("daily"),
		cron.New().Job("report"),
	)
	is.NoErr(err)
	is.Equal(db.queries, []string{`INSERT INTO "public"."crons" ("job", "frequency") VALUES ($1, $2), ($3, DEFAULT) RETURNING "id", "job", "frequency"`})
	is.Equal(len(crons), 2)
	is.Equal(crons[0].ID, 1)
	is.Equal(crons[0].Job, "standup")
	is.Equal(*crons[0].Frequency, "daily")
	is.Equal(crons[1].ID, 2)
	is.Equal(crons[1].Job, "report")
	is.Equal(crons[1].Frequency, nil)
}

func TestCreateManyDefaults(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	teams, err := team.CreateMany(t.Context(), db,
		team.New().Token(1).TeamName("jack").Active(false),
		team.New().Token(2).TeamName("jill"),
	)
	is.NoErr(err)
	is.Equal(len(teams), 2)
	is.Equal(teams[0].Active, false)
	is.Equal(teams[1].Active, true) // DEFAULT, not NULL
}

func TestCreateManyDefaultValues(t *testing.T) {
	is := is.New(t)
	db := connect(t, "frame_gotos")
	frameGotos, err := framegoto.CreateMany(t.Context(), db, framegoto.New(), framegoto.New())
	is.NoErr(err)
	is.Equal(db.queries, []string{`INSERT INTO "public"."frame_gotos" ("id") VALUES (DEFAULT), (DEFAULT) RETURNING "id"`})
	is.Equal(len(frameGotos), 2)
	is.Equal(frameGotos[0].ID, 1)
	is.Equal(frameGotos[1].ID, 2)
}

// inputs of any table can be created together, e.g. to seed a database
func TestCreatable(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams", "crons")
	inputs := []pogo.Creatable{
		team.New().Token(1).TeamName("jack"),
		cron.New().Job("standup"),
	}
	for _, input := range inputs {
		is.NoErr(input.Create(t.Context(), db))
	}
	teams, err := team.FindMany(t.Context(), db, team.Where())
	is.NoErr(err)
	is.Equal(names(teams), []string{"jack"})
	crons, err := cron.FindMany(t.Context(), db, cron.Where())
	is.NoErr(err)
	is.Equal(len(crons), 1)
	is.Equal(crons[0].Job, "standup")
}

func TestCreateManyEmpty(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	crons, err := cron.CreateMany(t.Context(), db)
	is.NoErr(err)
	is.Equal(len(db.queries), 0)
	is.Equal(crons, []*pogo.Cron{})
}

func TestCreateEnum(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	teamRow, err := team.Create(t.Context(), db, team.New().Token(10).TeamName("jack"))
	is.NoErr(err)
	teammateRow, err := teammate.Create(t.Context(), db, teammate.New().
		TeamID(teamRow.ID).
		SlackID("U1").
		Username("alice").
		Timezone("UTC"),
	)
	is.NoErr(err)
	standupRow, err := standup.Create(t.Context(), db, standup.New().
		TeamID(teamRow.ID).
		Name("daily").
		Channel("C1").
		Time("09:00").
		Timezone("UTC"),
	)
	is.NoErr(err)
	reportRow, err := report.Create(t.Context(), db, report.New().
		TeammateID(teammateRow.ID).
		StandupID(standupRow.ID).
		Status(pogo.ReportStatusComplete),
	)
	is.NoErr(err)
	is.Equal(reportRow.Status, pogo.ReportStatusComplete)
	is.Equal(reportRow.PostID, nil)
	// defaults to ASKED
	reportRow, err = report.Create(t.Context(), db, report.New().
		TeammateID(teammateRow.ID).
		StandupID(standupRow.ID),
	)
	is.NoErr(err)
	is.Equal(reportRow.Status, pogo.ReportStatusAsked)
}

func TestCreateTypes(t *testing.T) {
	is := is.New(t)
	db := connect(t, "convos", "exercises", "hosts", "sessions")

	// jsonb
	convoRow, err := convo.Create(t.Context(), db, convo.New().
		User("alice").
		State(json.RawMessage(`{"step":1}`)).
		TTL(60),
	)
	is.NoErr(err)
	is.Equal(string(convoRow.State), `{"step": 1}`)
	is.Equal(*convoRow.TTL, 60)

	// decimal
	exerciseRow, err := exercise.Create(t.Context(), db, exercise.New().Distance(1.5))
	is.NoErr(err)
	is.Equal(exerciseRow.Distance, 1.5)

	// bigserial and timestamps
	crawledAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	hostRow, err := host.Create(t.Context(), db, host.New().
		Name("example.com").
		CrawledAt(crawledAt),
	)
	is.NoErr(err)
	is.Equal(hostRow.ID, int64(1))
	is.True(hostRow.CrawledAt.Equal(crawledAt))
	is.True(!hostRow.CreatedAt.IsZero())

	// bytea and bigint
	sessionRow, err := session.Create(t.Context(), db, session.New().
		ID("abc").
		Data([]byte("hello")).
		Expiry(42),
	)
	is.NoErr(err)
	is.Equal(sessionRow.Data, []byte("hello"))
	is.Equal(sessionRow.Expiry, int64(42))
}

func TestCreateCollisions(t *testing.T) {
	is := is.New(t)
	db := connect(t, "inputs")
	inputRow, err := input.Create(t.Context(), db, input.New().
		In("in").
		Columns("columns").
		Values("values").
		Set("set").
		Row("row").
		NullableValue(nil),
	)
	is.NoErr(err)
	is.Equal(inputRow.ID, 1)
	is.Equal(*inputRow.In, "in")
	is.Equal(*inputRow.Columns, "columns")
	is.Equal(*inputRow.Values, "values")
	is.Equal(*inputRow.Set, "set")
	is.Equal(*inputRow.Row, "row")
	is.Equal(inputRow.Value, nil)
}

// createTeams creates teams named jack, jill and john with tokens 1, 2 and 3.
// Only jill has an email.
func createTeams(t testing.TB, db *testDB) []*pogo.Team {
	t.Helper()
	is := is.New(t)
	teams, err := team.CreateMany(t.Context(), db,
		team.New().Token(1).TeamName("jack").Scope([]string{"chat"}),
		team.New().Token(2).TeamName("jill").Email("jill@example.com").Scope([]string{"chat", "bot"}).Active(false),
		team.New().Token(3).TeamName("john"),
	)
	is.NoErr(err)
	db.queries = nil
	return teams
}

func names(teams []*pogo.Team) (names []string) {
	for _, row := range teams {
		names = append(names, row.TeamName)
	}
	return names
}

func TestFind(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	row, err := team.Find(t.Context(), db, team.Where().TeamName("jill"))
	is.NoErr(err)
	is.Equal(row.Token, 2)
	is.Equal(db.queries, []string{`SELECT "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user" FROM "public"."teams" WHERE "team_name" = $1 LIMIT $2`})
	// first by order
	row, err = team.Find(t.Context(), db, team.OrderBy().TokenDesc())
	is.NoErr(err)
	is.Equal(row.TeamName, "john")
	// not found
	row, err = team.Find(t.Context(), db, team.Where().TeamName("jim"))
	is.True(pogo.IsNotFound(err))
	is.Equal(err.Error(), "pogo: team not found")
	is.Equal(row, nil)
}

func TestFindBy(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams", "variables")
	teams := createTeams(t, db)
	// primary key
	teamRow, err := team.FindByID(t.Context(), db, teams[1].ID)
	is.NoErr(err)
	is.Equal(teamRow.TeamName, "jill")
	// unique
	teamRow, err = team.FindByToken(t.Context(), db, 3)
	is.NoErr(err)
	is.Equal(teamRow.TeamName, "john")
	_, err = team.FindByToken(t.Context(), db, 4)
	is.True(pogo.IsNotFound(err))
	// composite primary key and unique
	_, err = variable.Create(t.Context(), db, variable.New().Name("app").Key("port").Value("3000").Email("a@example.com").Count(1))
	is.NoErr(err)
	variableRow, err := variable.FindByNameAndKey(t.Context(), db, "app", "port")
	is.NoErr(err)
	is.Equal(variableRow.Value, "3000")
	variableRow, err = variable.FindByValueAndEmail(t.Context(), db, "3000", "a@example.com")
	is.NoErr(err)
	is.Equal(variableRow.Key, "port")
}

func TestFindMany(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	// everything
	teams, err := team.FindMany(t.Context(), db, team.Where(), team.OrderBy().TokenAsc())
	is.NoErr(err)
	is.Equal(names(teams), []string{"jack", "jill", "john"})
	// filters are combined with AND, and params are numbered in order
	db.queries = nil
	teams, err = team.FindMany(t.Context(), db,
		team.Where().TeamNameStartsWith("j").TokenGt(1),
		team.OrderBy().TeamNameDesc(),
	)
	is.NoErr(err)
	is.Equal(names(teams), []string{"john", "jill"})
	is.Equal(db.queries, []string{`SELECT "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user" FROM "public"."teams" WHERE "team_name" LIKE $1 ESCAPE '\' AND "token" > $2 ORDER BY "team_name" DESC`})
	// no matches
	teams, err = team.FindMany(t.Context(), db, team.Where().TeamName("jim"))
	is.NoErr(err)
	is.Equal(teams, []*pogo.Team{})
}

func TestWhere(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	find := func(filter *team.Filter) []string {
		t.Helper()
		teams, err := team.FindMany(t.Context(), db, filter, team.OrderBy().TokenAsc())
		is.NoErr(err)
		return names(teams)
	}
	// strings
	is.Equal(find(team.Where().TeamNameNot("jack")), []string{"jill", "john"})
	is.Equal(find(team.Where().TeamNameContains("i")), []string{"jill"})
	is.Equal(find(team.Where().TeamNameNotContains("i")), []string{"jack", "john"})
	is.Equal(find(team.Where().TeamNameEndsWith("hn")), []string{"john"})
	is.Equal(find(team.Where().TeamNameNotStartsWith("jo")), []string{"jack", "jill"})
	is.Equal(find(team.Where().TeamNameIn("jack", "john")), []string{"jack", "john"})
	is.Equal(find(team.Where().TeamNameNotIn("jack", "john")), []string{"jill"})
	is.Equal(find(team.Where().TeamNameIn()), nil)
	is.Equal(find(team.Where().TeamNameNotIn()), []string{"jack", "jill", "john"})
	// numbers
	is.Equal(find(team.Where().TokenLt(2)), []string{"jack"})
	is.Equal(find(team.Where().TokenLte(2)), []string{"jack", "jill"})
	is.Equal(find(team.Where().TokenGte(2)), []string{"jill", "john"})
	is.Equal(find(team.Where().TokenIn(1, 3)), []string{"jack", "john"})
	// booleans
	is.Equal(find(team.Where().Active(false)), []string{"jill"})
	is.Equal(find(team.Where().ActiveNot(false)), []string{"jack", "john"})
	// nullable
	email := "jill@example.com"
	is.Equal(find(team.Where().NullableEmail(nil)), []string{"jack", "john"})
	is.Equal(find(team.Where().NullableEmailNot(nil)), []string{"jill"})
	is.Equal(find(team.Where().NullableEmail(&email)), []string{"jill"})
	is.Equal(find(team.Where().Email(email)), []string{"jill"})
	// arrays
	is.Equal(find(team.Where().ScopeAll([]string{"chat", "bot"})), []string{"jill"})
	is.Equal(find(team.Where().ScopeAny([]string{"bot", "voice"})), []string{"jill"})
	is.Equal(find(team.Where().ScopeNotAny([]string{"bot"})), []string{"jack", "john"})
	is.Equal(find(team.Where().Scope([]string{"chat"})), []string{"jack"})
}

// LIKE's wildcards and escape character in a value match literally
func TestWhereLike(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	_, err := team.CreateMany(t.Context(), db,
		team.New().Token(1).TeamName("my_api"),
		team.New().Token(2).TeamName("myXapi"),
		team.New().Token(3).TeamName("100%"),
		team.New().Token(4).TeamName(`back\slash`),
	)
	is.NoErr(err)
	find := func(filter *team.Filter) []string {
		t.Helper()
		teams, err := team.FindMany(t.Context(), db, filter, team.OrderBy().TokenAsc())
		is.NoErr(err)
		return names(teams)
	}
	is.Equal(find(team.Where().TeamNameStartsWith("my_")), []string{"my_api"})
	is.Equal(find(team.Where().TeamNameNotStartsWith("my_")), []string{"myXapi", "100%", `back\slash`})
	is.Equal(find(team.Where().TeamNameContains("%")), []string{"100%"})
	is.Equal(find(team.Where().TeamNameNotContains("_")), []string{"myXapi", "100%", `back\slash`})
	is.Equal(find(team.Where().TeamNameContains(`\s`)), []string{`back\slash`})
	is.Equal(find(team.Where().TeamNameEndsWith(`\`)), nil)
	is.Equal(find(team.Where().TeamNameNotEndsWith("0%")), []string{"my_api", "myXapi", `back\slash`})
}

func TestWhereOr(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	find := func(filter *team.Filter) []string {
		t.Helper()
		teams, err := team.FindMany(t.Context(), db, filter, team.OrderBy().TokenAsc())
		is.NoErr(err)
		return names(teams)
	}
	// each filter's chain is combined with AND, and the Or with the rest of the chain
	is.Equal(find(team.Where().TokenLt(3).Or(team.Where().TeamName("jack"), team.Where().Active(false).TokenIn(2, 3))), []string{"jack", "jill"})
	is.Equal(db.queries, []string{`SELECT "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user" FROM "public"."teams" WHERE "token" < $1 AND (("team_name" = $2) OR ("active" = $3 AND "token" = ANY($4))) ORDER BY "token" ASC`})
	is.Equal(find(team.Where().Not(team.Where().TeamName("jack").Active(true))), []string{"jill", "john"})
	is.Equal(find(team.Where().Not(team.Where().Or(team.Where().Token(1), team.Where().Token(3)))), []string{"jill"})
	// an empty filter matches every row, and an empty Or none
	is.Equal(find(team.Where().Or(team.Where(), team.Where().Token(1))), []string{"jack", "jill", "john"})
	is.Equal(find(team.Where().Or()), nil)
	is.Equal(find(team.Where().Not(team.Where())), nil)
	// an Or of empty filters isn't a condition
	_, err := team.UpdateMany(t.Context(), db, team.New().CostPerUser(5), team.Where().Or(team.Where()))
	is.True(err != nil)
	// update and delete take them too
	teams, err := team.DeleteMany(t.Context(), db, team.Where().Or(team.Where().Token(1), team.Where().Token(3)))
	is.NoErr(err)
	is.Equal(names(teams), []string{"jack", "john"})
}

func TestWhereTypes(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams", "convos", "hosts", "sessions")
	// enums
	teamRow, err := team.Create(t.Context(), db, team.New().Token(10).TeamName("jack"))
	is.NoErr(err)
	teammateRow, err := teammate.Create(t.Context(), db, teammate.New().TeamID(teamRow.ID).SlackID("U1").Username("alice").Timezone("UTC"))
	is.NoErr(err)
	standupRow, err := standup.Create(t.Context(), db, standup.New().TeamID(teamRow.ID).Name("daily").Channel("C1").Time("09:00").Timezone("UTC"))
	is.NoErr(err)
	_, err = report.CreateMany(t.Context(), db,
		report.New().TeammateID(teammateRow.ID).StandupID(standupRow.ID).Status(pogo.ReportStatusComplete),
		report.New().TeammateID(teammateRow.ID).StandupID(standupRow.ID).Status(pogo.ReportStatusSkip),
	)
	is.NoErr(err)
	reports, err := report.FindMany(t.Context(), db, report.Where().Status(pogo.ReportStatusSkip))
	is.NoErr(err)
	is.Equal(len(reports), 1)
	reports, err = report.FindMany(t.Context(), db, report.Where().StatusIn(pogo.ReportStatusSkip, pogo.ReportStatusComplete))
	is.NoErr(err)
	is.Equal(len(reports), 2)
	// jsonb
	_, err = convo.Create(t.Context(), db, convo.New().User("alice").State(json.RawMessage(`{"step":1}`)))
	is.NoErr(err)
	convoRow, err := convo.Find(t.Context(), db, convo.Where().State(json.RawMessage(`{"step": 1}`)))
	is.NoErr(err)
	is.Equal(convoRow.User, "alice")
	// timestamps
	crawledAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	_, err = host.Create(t.Context(), db, host.New().Name("example.com").CrawledAt(crawledAt))
	is.NoErr(err)
	_, err = host.Find(t.Context(), db, host.Where().CrawledAtGt(crawledAt.Add(-time.Hour)))
	is.NoErr(err)
	_, err = host.Find(t.Context(), db, host.Where().CrawledAtGt(crawledAt))
	is.True(pogo.IsNotFound(err))
	// bytes
	_, err = session.Create(t.Context(), db, session.New().ID("abc").Data([]byte("hello")).Expiry(42))
	is.NoErr(err)
	sessionRow, err := session.Find(t.Context(), db, session.Where().Data([]byte("hello")))
	is.NoErr(err)
	is.Equal(sessionRow.ID, "abc")
}

func TestUpdate(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	teams, err := team.UpdateMany(t.Context(), db, team.New().TeamName("jane").NullableEmail(nil), team.Where().TeamName("jill"))
	is.NoErr(err)
	is.Equal(len(teams), 1)
	is.Equal(teams[0].TeamName, "jane")
	is.Equal(teams[0].Email, nil)
	is.Equal(teams[0].Token, 2)
	// set params come before the where params
	is.Equal(db.queries, []string{`UPDATE "public"."teams" SET "team_name" = $1, "email" = $2 WHERE "team_name" = $3 RETURNING "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user"`})
	// nothing to update sets a column to itself, so the rows are still locked
	db.queries = nil
	teams, err = team.UpdateMany(t.Context(), db, team.New(), team.Where().TeamName("jane")) //pogo:ignore testing an input without columns
	is.NoErr(err)
	is.Equal(len(teams), 1)
	is.Equal(teams[0].TeamName, "jane")
	is.Equal(db.queries, []string{`UPDATE "public"."teams" SET "id" = "id" WHERE "team_name" = $1 RETURNING "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user"`})
}

func TestUpdateBy(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	teams := createTeams(t, db)
	row, err := team.UpdateByID(t.Context(), db, teams[0].ID, team.New().Active(false))
	is.NoErr(err)
	is.Equal(row.TeamName, "jack")
	is.Equal(row.Active, false)
	row, err = team.UpdateByToken(t.Context(), db, 3, team.New().FreeTeammates(10))
	is.NoErr(err)
	is.Equal(row.TeamName, "john")
	is.Equal(row.FreeTeammates, 10)
	_, err = team.UpdateByToken(t.Context(), db, 4, team.New().FreeTeammates(10))
	is.True(pogo.IsNotFound(err))
}

func TestUpdateMany(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	teams, err := team.UpdateMany(t.Context(), db, team.New().CostPerUser(5), team.Where().TokenIn(1, 3))
	is.NoErr(err)
	is.Equal(len(teams), 2)
	is.Equal(teams[0].CostPerUser, 5)
	is.Equal(teams[1].CostPerUser, 5)
	row, err := team.FindByToken(t.Context(), db, 2)
	is.NoErr(err)
	is.Equal(row.CostPerUser, 1)
	// no matches
	teams, err = team.UpdateMany(t.Context(), db, team.New().CostPerUser(5), team.Where().Token(4))
	is.NoErr(err)
	is.Equal(teams, []*pogo.Team{})
}

func TestDelete(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	teams := createTeams(t, db)
	row, err := team.DeleteByToken(t.Context(), db, 1)
	is.NoErr(err)
	is.Equal(row.TeamName, "jack")
	is.Equal(db.queries, []string{`DELETE FROM "public"."teams" WHERE "token" = $1 RETURNING "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user"`})
	row, err = team.DeleteByID(t.Context(), db, teams[1].ID)
	is.NoErr(err)
	is.Equal(row.TeamName, "jill")
	_, err = team.DeleteByID(t.Context(), db, teams[1].ID)
	is.True(pogo.IsNotFound(err))
	remaining, err := team.FindMany(t.Context(), db)
	is.NoErr(err)
	is.Equal(names(remaining), []string{"john"})
}

func TestDeleteMany(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	teams, err := team.DeleteMany(t.Context(), db, team.Where().TokenGte(2))
	is.NoErr(err)
	is.Equal(len(teams), 2)
	is.Equal(db.queries, []string{`DELETE FROM "public"."teams" WHERE "token" >= $1 RETURNING "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user"`})
	remaining, err := team.FindMany(t.Context(), db)
	is.NoErr(err)
	is.Equal(names(remaining), []string{"jack"})
}

func TestUpsert(t *testing.T) {
	is := is.New(t)
	db := connect(t, "crons")
	// creates
	row, err := cron.UpsertByJob(t.Context(), db, cron.New().Job("standup").Frequency("daily"))
	is.NoErr(err)
	is.Equal(row.Job, "standup")
	is.Equal(db.queries, []string{`INSERT INTO "public"."crons" ("job", "frequency") VALUES ($1, $2) ON CONFLICT ("job") DO UPDATE SET "job" = excluded."job", "frequency" = excluded."frequency" RETURNING "id", "job", "frequency"`})
	// updates the set columns
	updated, err := cron.UpsertByJob(t.Context(), db, cron.New().Job("standup").Frequency("weekly"))
	is.NoErr(err)
	is.Equal(updated.ID, row.ID)
	is.Equal(*updated.Frequency, "weekly")
	crons, err := cron.FindMany(t.Context(), db)
	is.NoErr(err)
	is.Equal(len(crons), 1)
	// the input must set the key
	db.queries = nil
	_, err = cron.UpsertByJob(t.Context(), db, cron.New().Frequency("daily")) //pogo:ignore testing the error
	is.Equal(err.Error(), `pogo: unable to upsert cron: missing "job"`)
	is.Equal(len(db.queries), 0)
	// keys the database generates can't be upserted by
	code, err := os.ReadFile(filepath.Join("internal", "pogo", "cron", "cron.go"))
	is.NoErr(err)
	is.True(!strings.Contains(string(code), "func UpsertByID("))
}

func TestUpsertBy(t *testing.T) {
	is := is.New(t)
	db := connect(t, "variables")
	// composite primary key
	_, err := variable.UpsertByNameAndKey(t.Context(), db, variable.New().Name("app").Key("port").Value("3000").Email("a@example.com").Count(1))
	is.NoErr(err)
	row, err := variable.UpsertByNameAndKey(t.Context(), db, variable.New().Name("app").Key("port").Value("4000").Email("a@example.com").Count(2))
	is.NoErr(err)
	is.Equal(row.Value, "4000")
	is.Equal(row.Count, 2)
	// every column of the key must be set
	_, err = variable.UpsertByNameAndKey(t.Context(), db, variable.New().Name("app").Value("4000").Email("a@example.com").Count(2)) //pogo:ignore testing the error
	is.Equal(err.Error(), `pogo: unable to upsert variable: missing "key"`)
	// unique constraint
	row, err = variable.UpsertByValueAndEmail(t.Context(), db, variable.New().Value("4000").Email("a@example.com").Name("app").Key("port").Count(3))
	is.NoErr(err)
	is.Equal(row.Count, 3)
}

func TestLimit(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	order := team.OrderBy().TokenAsc()
	teams, err := team.FindMany(t.Context(), db, team.Where().TokenGt(0), order, team.Limit(2), team.Offset(1))
	is.NoErr(err)
	is.Equal(names(teams), []string{"jill", "john"})
	is.Equal(db.queries, []string{`SELECT "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user" FROM "public"."teams" WHERE "token" > $1 ORDER BY "token" ASC LIMIT $2 OFFSET $3`})
	// pages
	teams, err = team.FindMany(t.Context(), db, order, team.Limit(2))
	is.NoErr(err)
	is.Equal(names(teams), []string{"jack", "jill"})
	teams, err = team.FindMany(t.Context(), db, order, team.Limit(2), team.Offset(2))
	is.NoErr(err)
	is.Equal(names(teams), []string{"john"})
	// the last limit is used
	db.queries = nil
	teams, err = team.FindMany(t.Context(), db, order, team.Limit(1), team.Limit(2))
	is.NoErr(err)
	is.Equal(names(teams), []string{"jack", "jill"})
	is.Equal(db.queries, []string{`SELECT "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user" FROM "public"."teams" ORDER BY "token" ASC LIMIT $1`})
	// find always limits to 1, but uses the offset
	teamRow, err := team.Find(t.Context(), db, order, team.Limit(10), team.Offset(1))
	is.NoErr(err)
	is.Equal(teamRow.TeamName, "jill")
}

// updates and deletes need a filter with a condition, and UpdateAll and
// DeleteAll change every row
func TestUpdateDeleteAll(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "teams")
	createTeams(t, db)
	_, err := team.UpdateMany(ctx, db, team.New().CostPerUser(5), team.Where()) //pogo:ignore testing the error
	is.Equal(err.Error(), "pogo: unable to update team: no filter, use UpdateAll to update every row")
	_, err = team.DeleteMany(ctx, db, nil) //pogo:ignore testing the error
	is.Equal(err.Error(), "pogo: unable to delete team: no filter, use DeleteAll to delete every row")
	// nothing ran
	is.Equal(len(db.queries), 0)
	teams, err := team.UpdateAll(ctx, db, team.New().CostPerUser(5))
	is.NoErr(err)
	is.Equal(len(teams), 3)
	is.Equal(db.queries[0], `UPDATE "public"."teams" SET "cost_per_user" = $1 RETURNING "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user"`)
	teams, err = team.DeleteAll(ctx, db)
	is.NoErr(err)
	is.Equal(len(teams), 3)
	is.Equal(db.queries[1], `DELETE FROM "public"."teams" RETURNING "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user"`)
}

func TestExecUpdateDelete(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "teams")
	createTeams(t, db)
	_, err := team.ExecUpdateMany(ctx, db, team.New().CostPerUser(5), team.Where()) //pogo:ignore testing the error
	is.Equal(err.Error(), "pogo: unable to update team: no filter, use ExecUpdateAll to update every row")
	_, err = team.ExecDeleteMany(ctx, db, nil) //pogo:ignore testing the error
	is.Equal(err.Error(), "pogo: unable to delete team: no filter, use ExecDeleteAll to delete every row")
	is.Equal(len(db.queries), 0)

	n, err := team.ExecUpdateMany(ctx, db, team.New().CostPerUser(5), team.Where().TokenGt(1))
	is.NoErr(err)
	is.Equal(n, int64(2))
	is.Equal(db.queries, []string{`UPDATE "public"."teams" SET "cost_per_user" = $1 WHERE "token" > $2`})

	db.queries = nil
	n, err = team.ExecUpdateAll(ctx, db, team.New().CostPerUser(7))
	is.NoErr(err)
	is.Equal(n, int64(3))
	is.Equal(db.queries, []string{`UPDATE "public"."teams" SET "cost_per_user" = $1`})

	db.queries = nil
	n, err = team.ExecDeleteMany(ctx, db, team.Where().TokenGt(1))
	is.NoErr(err)
	is.Equal(n, int64(2))
	is.Equal(db.queries, []string{`DELETE FROM "public"."teams" WHERE "token" > $1`})

	db.queries = nil
	n, err = team.ExecDeleteAll(ctx, db)
	is.NoErr(err)
	is.Equal(n, int64(1))
	is.Equal(db.queries, []string{`DELETE FROM "public"."teams"`})
}

func TestBoundedUpdateDelete(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "teams", "variables")
	createTeams(t, db)

	// bounded ExecUpdateMany updates only the first 2 by token
	n, err := team.ExecUpdateMany(ctx, db,
		team.New().CostPerUser(9),
		team.Where().TokenGt(0),
		team.OrderBy().TokenAsc(),
		team.Limit(2),
	)
	is.NoErr(err)
	is.Equal(n, int64(2))
	is.Equal(db.queries, []string{`UPDATE "public"."teams" SET "cost_per_user" = $1 WHERE "id" IN (SELECT "id" FROM "public"."teams" WHERE "token" > $2 ORDER BY "token" ASC LIMIT $3)`})
	updated, err := team.FindMany(ctx, db, team.Where().CostPerUser(9), team.OrderBy().TokenAsc())
	is.NoErr(err)
	is.Equal(names(updated), []string{"jack", "jill"})

	// bounded UpdateMany with ForUpdate().SkipLocked() inside a transaction
	tx, err := db.Begin(ctx)
	is.NoErr(err)
	defer tx.Rollback(ctx)
	db.queries = nil
	rows, err := team.UpdateMany(ctx, tx,
		team.New().CostPerUser(11),
		team.Where().TokenGt(0),
		team.OrderBy().TokenDesc(),
		team.Limit(1),
		team.ForUpdate().SkipLocked(),
	)
	is.NoErr(err)
	is.Equal(names(rows), []string{"john"})
	is.Equal(db.queries, []string{`UPDATE "public"."teams" SET "cost_per_user" = $1 WHERE "id" IN (SELECT "id" FROM "public"."teams" WHERE "token" > $2 ORDER BY "token" DESC LIMIT $3 FOR UPDATE SKIP LOCKED) RETURNING "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user"`})
	is.NoErr(tx.Commit(ctx))

	// lock without a transaction fails
	_, err = team.ExecDeleteMany(ctx, db, team.Where().TokenGt(0), team.OrderBy().TokenAsc(), team.Limit(1), team.ForUpdate())
	is.Equal(err.Error(), "pogo: unable to delete team: FOR UPDATE needs a transaction")

	// bounded ExecDeleteMany deletes only the first 2 by token
	db.queries = nil
	n, err = team.ExecDeleteMany(ctx, db,
		team.Where().TokenGt(0),
		team.OrderBy().TokenAsc(),
		team.Limit(2),
	)
	is.NoErr(err)
	is.Equal(n, int64(2))
	is.Equal(db.queries, []string{`DELETE FROM "public"."teams" WHERE "id" IN (SELECT "id" FROM "public"."teams" WHERE "token" > $1 ORDER BY "token" ASC LIMIT $2)`})
	left, err := team.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(names(left), []string{"john"})

	// composite primary key
	_, err = variable.CreateMany(ctx, db,
		variable.New().Name("app").Key("a").Value("1").Email("a@example.com").Count(1),
		variable.New().Name("app").Key("b").Value("2").Email("b@example.com").Count(2),
		variable.New().Name("app").Key("c").Value("3").Email("c@example.com").Count(3),
	)
	is.NoErr(err)
	db.queries = nil
	n, err = variable.ExecDeleteMany(ctx, db, variable.Where().Name("app"), variable.OrderBy().CountAsc(), variable.Limit(2))
	is.NoErr(err)
	is.Equal(n, int64(2))
	is.Equal(db.queries, []string{`DELETE FROM "public"."variables" WHERE ("name", "key") IN (SELECT "name", "key" FROM "public"."variables" WHERE "name" = $1 ORDER BY "count" ASC LIMIT $2)`})
	vars, err := variable.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(vars), 1)
	is.Equal(vars[0].Key, "c")

	// OrderBy without Limit fails
	db.queries = nil
	_, err = team.ExecDeleteMany(ctx, db, team.Where().TokenGt(0), team.OrderBy().TokenAsc()) //pogo:ignore testing the error
	is.Equal(err.Error(), "pogo: unable to delete team: an order needs a limit")
	is.Equal(len(db.queries), 0)

	// Include and Offset are rejected
	_, err = team.ExecDeleteMany(ctx, db, team.Where().TokenGt(0), team.Offset(1)) //pogo:ignore testing the error
	is.Equal(err.Error(), "pogo: unable to delete team: offset can't be used here")
	_, err = org.ExecDeleteMany(ctx, db, org.Where().ID(1), org.Include().Projects()) //pogo:ignore testing the error
	is.Equal(err.Error(), "pogo: unable to delete org: include can't be used here")

	// keyless table rejects Limit
	_, err = blog.ExecDeleteMany(ctx, db, blog.Where().Name("a"), blog.OrderBy().NameAsc(), blog.Limit(1))
	is.True(err != nil)
	is.Equal(err.Error(), "pogo: unable to delete blog: a limit or lock needs a primary key")
}

// conditions and includes from another table don't compile, and neither do
// conditions other than filters in updates, deletes and filters by related rows
func TestCrossTableConditions(t *testing.T) {
	is := is.New(t)
	out, err := exec.CommandContext(t.Context(), "go", "build", "-o", os.DevNull, "./testdata/crosstable").CombinedOutput()
	is.True(err != nil)
	is.True(strings.Contains(string(out), `*cron.Filter does not implement pogo.Condition[team.Team]`))
	is.True(strings.Contains(string(out), `*org.Includes does not implement pogo.Condition[project.Project]`))
	is.True(strings.Contains(string(out), `cannot use team.Limit(1) (value of interface type team.Condition) as *team.Filter value`))
	is.True(strings.Contains(string(out), `*project.Sort does not implement pogo.Where[pogo.Project] (missing method where)`))
}

func TestConditions(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	// build the conditions dynamically
	conds := []team.Condition{team.OrderBy().TokenAsc()}
	if paginate := true; paginate {
		conds = append(conds, team.Limit(1), team.Offset(1))
	}
	teams, err := team.FindMany(t.Context(), db, conds...)
	is.NoErr(err)
	is.Equal(names(teams), []string{"jill"})
}

func TestOrder(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	teams, err := team.FindMany(t.Context(), db, team.OrderBy().ActiveAsc().TokenDesc())
	is.NoErr(err)
	is.Equal(names(teams), []string{"jill", "john", "jack"})
	is.Equal(db.queries, []string{`SELECT "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user" FROM "public"."teams" ORDER BY "active" ASC, "token" DESC`})
	teams, err = team.FindMany(t.Context(), db, team.OrderBy().ActiveDesc().TeamNameAsc())
	is.NoErr(err)
	is.Equal(names(teams), []string{"jack", "john", "jill"})
}

func TestOrderNulls(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	// only jill has an email
	teams, err := team.FindMany(t.Context(), db, team.OrderBy().EmailAscNullsFirst().TokenAsc())
	is.NoErr(err)
	is.Equal(names(teams), []string{"jack", "john", "jill"})
	is.Equal(db.queries, []string{`SELECT "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user" FROM "public"."teams" ORDER BY "email" ASC NULLS FIRST, "token" ASC`})
	teams, err = team.FindMany(t.Context(), db, team.OrderBy().EmailDescNullsLast().TokenAsc())
	is.NoErr(err)
	is.Equal(names(teams), []string{"jill", "jack", "john"})
}

func TestUpsertWith(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "hosts", "crons")
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	updated := created.Add(time.Hour)
	// creates
	hostRow, err := host.UpsertWithByName(ctx, db,
		host.New().Name("example.com").CreatedAt(created).UpdatedAt(created),
		host.New().UpdatedAt(created),
	)
	is.NoErr(err)
	is.True(hostRow.CreatedAt.Equal(created))
	// updates only updated_at
	db.queries = nil
	hostRow, err = host.UpsertWithByName(ctx, db,
		host.New().Name("example.com").CreatedAt(updated).UpdatedAt(updated),
		host.New().UpdatedAt(updated),
	)
	is.NoErr(err)
	is.True(hostRow.CreatedAt.Equal(created))
	is.True(hostRow.UpdatedAt.Equal(updated))
	is.Equal(db.queries, []string{`INSERT INTO "public"."hosts" ("name", "created_at", "updated_at") VALUES ($1, $2, $3) ON CONFLICT ("name") DO UPDATE SET "updated_at" = $4 RETURNING "id", "name", "created_at", "updated_at", "crawl_key", "crawled_at"`})
	// the update's values can differ from the created ones
	_, err = cron.Create(ctx, db, cron.New().Job("standup").Frequency("daily"))
	is.NoErr(err)
	cronRow, err := cron.UpsertWithByJob(ctx, db, cron.New().Job("standup").Frequency("monthly"), cron.New().Frequency("weekly"))
	is.NoErr(err)
	is.Equal(*cronRow.Frequency, "weekly")
}

func TestFindOrCreate(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "crons", "variables")
	// creates
	cronRow, err := cron.FindOrCreateByJob(ctx, db, cron.New().Job("standup").Frequency("daily"))
	is.NoErr(err)
	is.Equal(*cronRow.Frequency, "daily")
	// finds the existing row without changing it
	db.queries = nil
	found, err := cron.FindOrCreateByJob(ctx, db, cron.New().Job("standup").Frequency("weekly"))
	is.NoErr(err)
	is.Equal(found.ID, cronRow.ID)
	is.Equal(*found.Frequency, "daily")
	is.Equal(db.queries, []string{`INSERT INTO "public"."crons" ("job", "frequency") VALUES ($1, $2) ON CONFLICT ("job") DO UPDATE SET "job" = excluded."job" RETURNING "id", "job", "frequency"`})
	// an empty update is the same
	found, err = cron.UpsertWithByJob(ctx, db, cron.New().Job("standup").Frequency("weekly"), cron.New())
	is.NoErr(err)
	is.Equal(*found.Frequency, "daily")
	// composite primary key
	variableRow, err := variable.FindOrCreateByNameAndKey(ctx, db, variable.New().Name("app").Key("port").Value("3000").Email("a@example.com").Count(1))
	is.NoErr(err)
	is.Equal(variableRow.Value, "3000")
	variableRow, err = variable.FindOrCreateByNameAndKey(ctx, db, variable.New().Name("app").Key("port").Value("4000").Email("b@example.com").Count(2))
	is.NoErr(err)
	is.Equal(variableRow.Value, "3000")
	is.Equal(variableRow.Count, 1)
}

func TestUpsertMany(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "crons")
	_, err := cron.Create(ctx, db, cron.New().Job("standup").Frequency("daily"))
	is.NoErr(err)
	db.queries = nil
	crons, err := cron.UpsertManyByJob(ctx, db,
		cron.New().Job("standup").Frequency("weekly"), // updates
		cron.New().Job("report"),                      // creates, with different columns
		cron.New().Job("report").Frequency("monthly"), // the same key again
	)
	is.NoErr(err)
	is.Equal(len(crons), 3)
	is.Equal(crons[0].ID, 1)
	is.Equal(*crons[0].Frequency, "weekly")
	is.Equal(crons[1].Job, "report")
	is.Equal(crons[1].Frequency, nil)
	is.Equal(crons[2].ID, crons[1].ID)
	is.Equal(*crons[2].Frequency, "monthly")
	// one batch, where each input only updates its own columns
	is.Equal(db.batches, 1)
	is.Equal(db.queries, []string{
		`INSERT INTO "public"."crons" ("job", "frequency") VALUES ($1, $2) ON CONFLICT ("job") DO UPDATE SET "job" = excluded."job", "frequency" = excluded."frequency" RETURNING "id", "job", "frequency"`,
		`INSERT INTO "public"."crons" ("job") VALUES ($1) ON CONFLICT ("job") DO UPDATE SET "job" = excluded."job" RETURNING "id", "job", "frequency"`,
		`INSERT INTO "public"."crons" ("job", "frequency") VALUES ($1, $2) ON CONFLICT ("job") DO UPDATE SET "job" = excluded."job", "frequency" = excluded."frequency" RETURNING "id", "job", "frequency"`,
	})
	// nothing to upsert
	db.queries, db.batches = nil, 0
	crons, err = cron.UpsertManyByJob(ctx, db)
	is.NoErr(err)
	is.Equal(crons, []*pogo.Cron{})
	is.Equal(db.batches, 0)
}

func TestUpsertManyAtomic(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "crons")
	// the second input reuses the first input's id, which isn't the conflict key
	_, err := cron.UpsertManyByJob(ctx, db, cron.New().Job("standup"), cron.New().Job("report").ID(1))
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	is.True(ok)
	is.Equal(pgErr.Code, "23505") // unique_violation
	// the first upsert was rolled back too
	crons, err := cron.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(crons), 0)
	// inputs must set the key, which is checked before sending anything
	db.queries, db.batches = nil, 0
	_, err = cron.UpsertManyByJob(ctx, db, cron.New().Job("standup"), cron.New().Frequency("daily")) //pogo:ignore testing the error
	is.Equal(err.Error(), `pogo: unable to upsert cron: input 2: missing "job"`)
	is.Equal(db.batches, 0)
}

func TestUpsertManyTransaction(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "variables")
	tx, err := db.Begin(ctx)
	is.NoErr(err)
	variables, err := variable.UpsertManyByNameAndKey(ctx, tx,
		variable.New().Name("app").Key("port").Value("3000").Email("a@example.com").Count(1),
		variable.New().Name("app").Key("host").Value("localhost").Email("b@example.com").Count(1),
	)
	is.NoErr(err)
	is.Equal(len(variables), 2)
	// visible inside the transaction, gone after rolling back
	variables, err = variable.FindMany(ctx, tx)
	is.NoErr(err)
	is.Equal(len(variables), 2)
	is.NoErr(tx.Rollback(ctx))
	variables, err = variable.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(variables), 0)
}

// types without a Go type are written and read as text
func TestFallbackTypes(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "measurements")
	row, err := measurement.Create(ctx, db, measurement.New().
		Ratio(0.5).
		Duration("1 day").
		Location("(1,2)").
		Pair("(1,hi)"),
	)
	is.NoErr(err)
	is.Equal(row.Ratio, float32(0.5))
	is.Equal(*row.Duration, "1 day")
	is.Equal(*row.Location, "(1,2)")
	is.Equal(*row.Pair, "(1,hi)")
	is.Equal(db.queries, []string{`INSERT INTO "public"."measurements" ("ratio", "duration", "location", "pair") VALUES ($1, $2, $3, $4) RETURNING "id", "ratio", "duration"::text, "location"::text, "pair"::text`})
	row, err = measurement.FindByID(ctx, db, row.ID)
	is.NoErr(err)
	is.Equal(*row.Location, "(1,2)")
	// no filters or sorts, since the database may not support them
	_, ok := reflect.TypeOf(measurement.Where()).MethodByName("Location")
	is.True(!ok)
	_, ok = reflect.TypeOf(measurement.OrderBy()).MethodByName("LocationAsc")
	is.True(!ok)
}

// JSON inputs take any value and marshal it
func TestJSONInput(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "convos")
	type state struct {
		Step int `json:"step"`
	}
	row, err := convo.Create(ctx, db, convo.New().User("alice").State(state{Step: 1}))
	is.NoErr(err)
	is.Equal(string(row.State), `{"step": 1}`)
	row, err = convo.Find(ctx, db, convo.Where().State(map[string]int{"step": 1}))
	is.NoErr(err)
	is.Equal(row.User, "alice")
	// raw JSON still works
	row, err = convo.UpdateByUser(ctx, db, "alice", convo.New().State(json.RawMessage(`{"step":2}`)))
	is.NoErr(err)
	is.Equal(string(row.State), `{"step": 2}`)
}

func TestEnumArrays(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "report_histories")
	history, err := reporthistory.Create(ctx, db, reporthistory.New().
		Statuses([]pogo.ReportStatus{pogo.ReportStatusAsked, pogo.ReportStatusSkip}).
		NullablePrevious(nil),
	)
	is.NoErr(err)
	is.Equal(history.Statuses, []pogo.ReportStatus{pogo.ReportStatusAsked, pogo.ReportStatusSkip})
	is.Equal(history.Previous, nil)
	is.Equal(db.queries, []string{`INSERT INTO "public"."report_histories" ("statuses", "previous") VALUES ($1::text[]::"public"."report_status"[], $2::text[]::"public"."report_status"[]) RETURNING "id", "statuses"::text[], "previous"::text[]`})
	// filters
	histories, err := reporthistory.FindMany(ctx, db, reporthistory.Where().StatusesAll([]pogo.ReportStatus{pogo.ReportStatusSkip}).NullablePrevious(nil))
	is.NoErr(err)
	is.Equal(len(histories), 1)
	histories, err = reporthistory.FindMany(ctx, db, reporthistory.Where().StatusesAny([]pogo.ReportStatus{pogo.ReportStatusComplete}))
	is.NoErr(err)
	is.Equal(len(histories), 0)
	// updates
	previous := []pogo.ReportStatus{pogo.ReportStatusComplete}
	history, err = reporthistory.UpdateByID(ctx, db, history.ID, reporthistory.New().NullablePrevious(&previous))
	is.NoErr(err)
	is.Equal(*history.Previous, previous)
	history, err = reporthistory.Find(ctx, db, reporthistory.Where().NullablePrevious(&previous))
	is.NoErr(err)
	is.Equal(len(history.Statuses), 2)
}

// mixed-case enums need their names quoted in casts
func TestMixedCaseEnum(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "tasks")
	row, err := task.Create(ctx, db, task.New().State(pogo.TaskStateDone).Color("red"))
	is.NoErr(err)
	is.Equal(row.State, pogo.TaskStateDone)
	is.Equal(*row.Color, "red")
	tasks, err := task.FindMany(ctx, db, task.Where().StateIn(pogo.TaskStateDone, pogo.TaskStateTodo))
	is.NoErr(err)
	is.Equal(len(tasks), 1)
}

// createOrgs creates two orgs, acme with members, projects, lanes and cards,
// and empty without any
func createOrgs(t testing.TB, db *testDB) {
	t.Helper()
	is := is.New(t)
	ctx := t.Context()
	_, err := org.CreateMany(ctx, db, org.New().Name("acme"), org.New().Name("empty"))
	is.NoErr(err)
	_, err = member.CreateMany(ctx, db, member.New().OrgID(1).Name("ann"), member.New().OrgID(1).Name("bob"))
	is.NoErr(err)
	_, err = agent.Create(ctx, db, agent.New().ID(1).Model("opus"))
	is.NoErr(err)
	_, err = profile.Create(ctx, db, profile.New().MemberID(2).Bio("hi"))
	is.NoErr(err)
	_, err = project.CreateMany(ctx, db, project.New().OrgID(1).Slug("api"), project.New().OrgID(1).Slug("web"))
	is.NoErr(err)
	_, err = memberproject.CreateMany(ctx, db,
		memberproject.New().MemberID(1).ProjectID(1).Role("owner"),
		memberproject.New().MemberID(2).ProjectID(1).Role("viewer"),
		memberproject.New().MemberID(2).ProjectID(2).Role("owner"),
	)
	is.NoErr(err)
	_, err = lane.CreateMany(ctx, db,
		lane.New().ProjectID(1).ManagerID(1).ReviewerID(2).Name("todo"),
		lane.New().ProjectID(1).Name("done"),
	)
	is.NoErr(err)
	_, err = card.CreateMany(ctx, db,
		card.New().LaneID(1).Title("one"),
		card.New().LaneID(1).ParentID(1).Title("two"),
		card.New().LaneID(2).Title("three"),
	)
	is.NoErr(err)
	_, err = label.CreateMany(ctx, db, label.New().Name("bug"), label.New().Name("feature"), label.New().Name("chore"))
	is.NoErr(err)
	_, err = cardlabel.CreateMany(ctx, db,
		cardlabel.New().CardID(1).LabelID(1),
		cardlabel.New().CardID(1).LabelID(2),
		cardlabel.New().CardID(2).LabelID(2),
	)
	is.NoErr(err)
	db.queries = nil
}

// pluck a string field from each row
func pluck[Row any](rows []*Row, field func(*Row) string) []string {
	values := []string{}
	for _, row := range rows {
		values = append(values, field(row))
	}
	return values
}

func TestIncludeHasMany(t *testing.T) {
	is := is.New(t)
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	orgs, err := org.FindMany(t.Context(), db,
		org.OrderBy().IDAsc(),
		org.Include().Projects(project.OrderBy().SlugDesc()),
	)
	is.NoErr(err)
	// in a transaction, so the queries read the same snapshot
	is.Equal(db.queries, []string{
		`begin isolation level repeatable read read only`,
		`SELECT "id", "name" FROM "public"."orgs" ORDER BY "id" ASC`,
		`SELECT "id", "org_id", "slug" FROM "public"."projects" WHERE "org_id" = ANY($1) ORDER BY "slug" DESC`,
		`rollback`,
	})
	is.Equal(pluck(orgs[0].Projects, func(p *pogo.Project) string { return p.Slug }), []string{"web", "api"})
	// included, but none
	is.Equal(orgs[1].Projects, []*pogo.Project{})
	// not included
	is.Equal(orgs[0].Members, nil) //pogo:ignore asserting it's nil
}

func TestIncludeBelongsTo(t *testing.T) {
	is := is.New(t)
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	lanes, err := lane.FindMany(t.Context(), db, lane.OrderBy().IDAsc(), lane.Include().Manager().Project())
	is.NoErr(err)
	is.Equal(len(db.queries), 5)
	is.Equal(db.queries[2], `SELECT "id", "org_id", "name" FROM "public"."members" WHERE "id" = ANY($1)`)
	is.Equal(lanes[0].Manager.Name, "ann")
	is.Equal(lanes[0].Project.Slug, "api")
	// the lanes share the project
	is.True(lanes[0].Project == lanes[1].Project)
	// included, but manager_id is NULL
	is.Equal(lanes[1].ManagerID, nil)
	is.Equal(lanes[1].Manager, nil)
	// not included
	is.Equal(lanes[0].Reviewer, nil) //pogo:ignore asserting it's nil
}

func TestIncludeHasOne(t *testing.T) {
	is := is.New(t)
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	members, err := member.FindMany(t.Context(), db, member.OrderBy().IDAsc(), member.Include().Agent().Profile())
	is.NoErr(err)
	is.Equal(len(db.queries), 5)
	// through the primary key
	is.Equal(members[0].Agent.Model, "opus")
	is.Equal(members[1].Agent, nil)
	// through a unique column
	is.Equal(members[0].Profile, nil)
	is.Equal(members[1].Profile.Bio, "hi")
}

func TestIncludeManyToMany(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	cards, err := card.FindMany(ctx, db, card.OrderBy().IDAsc(), card.Include().Labels(label.OrderBy().NameDesc()))
	is.NoErr(err)
	is.Equal(db.queries, []string{
		`begin isolation level repeatable read read only`,
		`SELECT "id", "lane_id", "parent_id", "title" FROM "public"."cards" ORDER BY "id" ASC`,
		`SELECT "card_id", "label_id" FROM "public"."cards_labels" WHERE "card_id" = ANY($1)`,
		`SELECT "id", "name" FROM "public"."labels" WHERE "id" = ANY($1) ORDER BY "name" DESC`,
		`rollback`,
	})
	name := func(row *pogo.Label) string { return row.Name }
	// in the order of the labels
	is.Equal(pluck(cards[0].Labels, name), []string{"feature", "bug"})
	is.Equal(pluck(cards[1].Labels, name), []string{"feature"})
	is.Equal(cards[2].Labels, []*pogo.Label{})
	// the cards share the label
	is.True(cards[0].Labels[0] == cards[1].Labels[0])
	// join tables with more columns can also include their rows
	projects, err := project.FindMany(ctx, db, project.OrderBy().IDAsc(), project.Include().Members().MemberProjects())
	is.NoErr(err)
	is.Equal(pluck(projects[0].Members, func(m *pogo.Member) string { return m.Name }), []string{"ann", "bob"})
	is.Equal(pluck(projects[0].MemberProjects, func(m *pogo.MemberProject) string { return m.Role }), []string{"owner", "viewer"})
	is.Equal(pluck(projects[1].Members, func(m *pogo.Member) string { return m.Name }), []string{"bob"})
}

func TestIncludeNested(t *testing.T) {
	is := is.New(t)
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	orgs, err := org.FindMany(t.Context(), db, org.OrderBy().IDAsc(), org.Include().Projects(
		project.Include().Lanes(
			lane.OrderBy().IDAsc(),
			lane.Include().Manager().Cards(card.Include().Parent().CardsByParent()),
		),
	))
	is.NoErr(err)
	// a query for the orgs and each of the 6 includes, no matter how many rows,
	// in one transaction
	is.Equal(len(db.queries), 9)
	lanes := orgs[0].Projects[0].Lanes
	is.Equal(pluck(lanes, func(l *pogo.Lane) string { return l.Name }), []string{"todo", "done"})
	is.Equal(lanes[0].Manager.Name, "ann")
	cards := lanes[0].Cards
	is.Equal(cards[0].Parent, nil)
	is.Equal(cards[1].Parent.Title, "one")
	is.Equal(pluck(cards[0].CardsByParent, func(c *pogo.Card) string { return c.Title }), []string{"two"})
	is.Equal(cards[1].CardsByParent, []*pogo.Card{})
	is.Equal(orgs[0].Projects[1].Lanes, []*pogo.Lane{})
}

func TestIncludeConditions(t *testing.T) {
	is := is.New(t)
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	// the conditions filter what's included, not which rows are found
	orgs, err := org.FindMany(t.Context(), db, org.OrderBy().IDAsc(), org.Include().Projects(project.Where().Slug("web")))
	is.NoErr(err)
	is.Equal(db.queries[2], `SELECT "id", "org_id", "slug" FROM "public"."projects" WHERE "org_id" = ANY($1) AND "slug" = $2`)
	is.Equal(len(orgs), 2)
	is.Equal(pluck(orgs[0].Projects, func(p *pogo.Project) string { return p.Slug }), []string{"web"})
}

func TestIncludeNoRows(t *testing.T) {
	is := is.New(t)
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	orgs, err := org.FindMany(t.Context(), db, org.Where().Name("missing"), org.Include().Projects().Members())
	is.NoErr(err)
	is.Equal(len(orgs), 0)
	is.Equal(db.queries, []string{
		`begin isolation level repeatable read read only`,
		`SELECT "id", "name" FROM "public"."orgs" WHERE "name" = $1`,
		`rollback`,
	})
}

func TestIncludeFind(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	row, err := org.Find(ctx, db, org.Where().Name("acme"), org.Include().Members())
	is.NoErr(err)
	is.Equal(len(row.Members), 2)
	row, err = org.FindByID(ctx, db, 1, org.Include().Projects())
	is.NoErr(err)
	is.Equal(len(row.Projects), 2)
	is.Equal(row.Members, nil) //pogo:ignore asserting it's nil
}

func TestIncludeJSON(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	orgs, err := org.FindMany(ctx, db, org.OrderBy().IDAsc(), org.Include().Projects())
	is.NoErr(err)
	data, err := json.Marshal(orgs)
	is.NoErr(err)
	// members weren't included and empty has no projects
	is.Equal(string(data), `[{"id":1,"name":"acme","projects":[{"id":1,"org_id":1,"slug":"api"},{"id":2,"org_id":1,"slug":"web"}]},{"id":2,"name":"empty","projects":[]}]`)
	// a NULL foreign key leaves out the column and the included row
	laneRow, err := lane.FindByID(ctx, db, 2, lane.Include().Manager())
	is.NoErr(err)
	data, err = json.Marshal(laneRow)
	is.NoErr(err)
	is.Equal(string(data), `{"id":2,"project_id":1,"name":"done"}`)
}

// includes read the same snapshot as the rows they're included in
func TestIncludeSnapshot(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	// delete the project, and its lanes, after the lanes are found
	db.before = func(sql string) {
		if strings.HasPrefix(sql, `SELECT "id", "org_id", "slug" FROM "public"."projects"`) {
			db.before = nil
			_, err := db.Exec(ctx, `DELETE FROM "public"."projects" WHERE "id" = 1`)
			is.NoErr(err)
		}
	}
	lanes, err := lane.FindMany(ctx, db, lane.Include().Project())
	is.NoErr(err)
	is.Equal(len(lanes), 2)
	is.Equal(lanes[0].Project.Slug, "api")
	lanes, err = lane.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(lanes), 0)
}

// includes use a transaction that's passed in
func TestIncludeTx(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	tx, err := db.Begin(ctx)
	is.NoErr(err)
	defer tx.Rollback(ctx)
	row, err := org.Create(ctx, tx, org.New().Name("acme"))
	is.NoErr(err)
	_, err = project.Create(ctx, tx, project.New().OrgID(row.ID).Slug("api"))
	is.NoErr(err)
	db.queries = nil
	// the rows aren't committed, so they're only found in the transaction
	row, err = org.FindByID(ctx, tx, row.ID, org.Include().Projects())
	is.NoErr(err)
	is.Equal(len(row.Projects), 1)
	is.Equal(len(db.queries), 2)
	is.NoErr(tx.Commit(ctx))
	orgs, err := org.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(orgs), 1)
}

// includes use a transaction begun with SQL on a connection
func TestIncludeConnTx(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	url, err := getUrl()
	is.NoErr(err)
	conn, err := pgx.Connect(ctx, url)
	is.NoErr(err)
	defer conn.Close(context.Background())
	_, err = conn.Exec(ctx, `BEGIN`)
	is.NoErr(err)
	row, err := org.Create(ctx, conn, org.New().Name("acme"))
	is.NoErr(err)
	_, err = project.Create(ctx, conn, project.New().OrgID(row.ID).Slug("api"))
	is.NoErr(err)
	row, err = org.FindByID(ctx, conn, row.ID, org.Include().Projects())
	is.NoErr(err)
	is.Equal(len(row.Projects), 1)
	// still in the transaction
	is.Equal(conn.PgConn().TxStatus(), byte('T'))
	_, err = conn.Exec(ctx, `COMMIT`)
	is.NoErr(err)
	orgs, err := org.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(orgs), 1)
}

func TestWhereBelongsTo(t *testing.T) {
	is := is.New(t)
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	lanes, err := lane.FindMany(t.Context(), db, lane.Where().Manager(member.Where().Name("ann")))
	is.NoErr(err)
	is.Equal(db.queries, []string{`SELECT "id", "project_id", "manager_id", "reviewer_id", "name" FROM "public"."lanes" WHERE "manager_id" IN (SELECT "id" FROM "public"."members" WHERE "name" = $1)`})
	is.Equal(pluck(lanes, func(l *pogo.Lane) string { return l.Name }), []string{"todo"})
	// a foreign key to its own table
	cards, err := card.FindMany(t.Context(), db, card.Where().Parent(card.Where().Title("one")))
	is.NoErr(err)
	is.Equal(pluck(cards, func(c *pogo.Card) string { return c.Title }), []string{"two"})
	// members that don't manage a lane, although the done lane has no manager
	db.queries = nil
	members, err := member.FindMany(t.Context(), db, member.Where().Not(member.Where().LanesByManager(lane.Where())))
	is.NoErr(err)
	is.Equal(db.queries, []string{`SELECT "id", "org_id", "name" FROM "public"."members" WHERE NOT ("id" IN (SELECT "manager_id" FROM "public"."lanes" WHERE "manager_id" IS NOT NULL))`})
	is.Equal(pluck(members, func(m *pogo.Member) string { return m.Name }), []string{"bob"})
}

func TestWhereHasMany(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	// any project matches
	orgs, err := org.FindMany(ctx, db, org.Where().Projects(project.Where()))
	is.NoErr(err)
	is.Equal(db.queries, []string{`SELECT "id", "name" FROM "public"."orgs" WHERE "id" IN (SELECT "org_id" FROM "public"."projects")`})
	is.Equal(pluck(orgs, func(o *pogo.Org) string { return o.Name }), []string{"acme"})
	// has one
	members, err := member.FindMany(ctx, db, member.Where().Agent(agent.Where().Model("opus")))
	is.NoErr(err)
	is.Equal(pluck(members, func(m *pogo.Member) string { return m.Name }), []string{"ann"})
	// many to many
	db.queries = nil
	cards, err := card.FindMany(ctx, db, card.OrderBy().IDAsc(), card.Where().Labels(label.Where().Name("feature")))
	is.NoErr(err)
	is.Equal(db.queries, []string{`SELECT "id", "lane_id", "parent_id", "title" FROM "public"."cards" WHERE "id" IN (SELECT "card_id" FROM "public"."cards_labels" WHERE "label_id" IN (SELECT "id" FROM "public"."labels" WHERE "name" = $1)) ORDER BY "id" ASC`})
	is.Equal(pluck(cards, func(c *pogo.Card) string { return c.Title }), []string{"one", "two"})
}

func TestWhereNested(t *testing.T) {
	is := is.New(t)
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	// params are numbered in order through the subqueries
	where := org.Where().Name("acme").Projects(project.Where().Slug("api").Lanes(lane.Where().Manager(member.Where().Name("ann"))))
	orgs, err := org.FindMany(t.Context(), db, where, org.Limit(5))
	is.NoErr(err)
	is.Equal(db.queries, []string{`SELECT "id", "name" FROM "public"."orgs" WHERE "name" = $1 AND "id" IN (SELECT "org_id" FROM "public"."projects" WHERE "slug" = $2 AND "id" IN (SELECT "project_id" FROM "public"."lanes" WHERE "manager_id" IN (SELECT "id" FROM "public"."members" WHERE "name" = $3))) LIMIT $4`})
	is.Equal(len(orgs), 1)
	orgs, err = org.FindMany(t.Context(), db, org.Where().Projects(project.Where().Lanes(lane.Where().Manager(member.Where().Name("bob")))))
	is.NoErr(err)
	is.Equal(len(orgs), 0)
	// an Or in a subquery
	db.queries = nil
	orgs, err = org.FindMany(t.Context(), db, org.Where().Projects(project.Where().Or(project.Where().Slug("none"), project.Where().Slug("web"))))
	is.NoErr(err)
	is.Equal(db.queries, []string{`SELECT "id", "name" FROM "public"."orgs" WHERE "id" IN (SELECT "org_id" FROM "public"."projects" WHERE (("slug" = $1) OR ("slug" = $2)))`})
	is.Equal(pluck(orgs, func(o *pogo.Org) string { return o.Name }), []string{"acme"})
}

// filtering by an association is separate from including it
func TestWhereInclude(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	orgs, err := org.FindMany(ctx, db, org.Where().Projects(project.Where().Slug("web")), org.Include().Projects())
	is.NoErr(err)
	is.Equal(len(orgs), 1)
	is.Equal(pluck(orgs[0].Projects, func(p *pogo.Project) string { return p.Slug }), []string{"api", "web"})
	// updates and deletes can filter by associations too
	lanes, err := lane.DeleteMany(ctx, db, lane.Where().Project(project.Where().Slug("api")).Manager(member.Where().Name("ann")))
	is.NoErr(err)
	is.Equal(pluck(lanes, func(l *pogo.Lane) string { return l.Name }), []string{"todo"})
}

// limits and offsets in an include apply to each parent's rows
func TestIncludeLimit(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	title := func(c *pogo.Card) string { return c.Title }
	// the newest card in each lane
	lanes, err := lane.FindMany(ctx, db, lane.OrderBy().IDAsc(), lane.Include().Cards(card.OrderBy().IDDesc(), card.Limit(1)))
	is.NoErr(err)
	is.Equal(db.queries[2], `SELECT "id", "lane_id", "parent_id", "title" FROM (SELECT *, row_number() OVER (PARTITION BY "lane_id" ORDER BY "id" DESC) AS "_pogo_row" FROM "public"."cards" WHERE "lane_id" = ANY($1)) AS "_pogo_rows" WHERE "_pogo_row" <= $2 ORDER BY "id" DESC`)
	is.Equal(pluck(lanes[0].Cards, title), []string{"two"})
	is.Equal(pluck(lanes[1].Cards, title), []string{"three"})
	// params are numbered after the filters, and the offset is skipped first
	db.queries = nil
	lanes, err = lane.FindMany(ctx, db, lane.OrderBy().IDAsc(), lane.Include().Cards(card.Where().TitleNot("zero"), card.OrderBy().IDAsc(), card.Offset(1), card.Limit(1)))
	is.NoErr(err)
	is.Equal(db.queries[2], `SELECT "id", "lane_id", "parent_id", "title" FROM (SELECT *, row_number() OVER (PARTITION BY "lane_id" ORDER BY "id" ASC) AS "_pogo_row" FROM "public"."cards" WHERE "lane_id" = ANY($1) AND "title" != $2) AS "_pogo_rows" WHERE "_pogo_row" > $3 AND "_pogo_row" <= $4 ORDER BY "id" ASC`)
	is.Equal(pluck(lanes[0].Cards, title), []string{"two"})
	is.Equal(lanes[1].Cards, []*pogo.Card{})
	// the rows found are still limited as a whole
	lanes, err = lane.FindMany(ctx, db, lane.OrderBy().IDAsc(), lane.Limit(1), lane.Include().Cards(card.OrderBy().IDAsc(), card.Limit(5)))
	is.NoErr(err)
	is.Equal(len(lanes), 1)
	is.Equal(len(lanes[0].Cards), 2)
}

// many to many includes apply limits and offsets to each parent's rows too
func TestIncludeLimitManyToMany(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	name := func(l *pogo.Label) string { return l.Name }
	include := card.Include().Labels(label.Where().NameNot("chore"), label.OrderBy().NameAsc(), label.Limit(1))
	cards, err := card.FindMany(ctx, db, card.OrderBy().IDAsc(), include)
	is.NoErr(err)
	// the limit applies to each card's links, so only the labels in them are found
	is.Equal(db.queries[2], `SELECT "_pogo_parent", "_pogo_child" FROM (SELECT *, row_number() OVER (PARTITION BY "_pogo_parent" ORDER BY "name" ASC) AS "_pogo_row" FROM "public"."labels" JOIN (SELECT "card_id" AS "_pogo_parent", "label_id" AS "_pogo_child" FROM "public"."cards_labels" WHERE "card_id" = ANY($1)) AS "_pogo_join" ON "_pogo_join"."_pogo_child" = "public"."labels"."id" WHERE "name" != $2) AS "_pogo_rows" WHERE "_pogo_row" <= $3 ORDER BY "name" ASC`)
	is.Equal(db.queries[3], `SELECT "id", "name" FROM "public"."labels" WHERE "id" = ANY($1) AND "name" != $2 ORDER BY "name" ASC`)
	is.Equal(pluck(cards[0].Labels, name), []string{"bug"})
	is.Equal(pluck(cards[1].Labels, name), []string{"feature"})
	is.Equal(cards[2].Labels, []*pogo.Label{})
	// the include can be reused
	cards, err = card.FindMany(ctx, db, card.OrderBy().IDAsc(), include)
	is.NoErr(err)
	is.Equal(pluck(cards[0].Labels, name), []string{"bug"})
	cards, err = card.FindMany(ctx, db, card.OrderBy().IDAsc(), card.Include().Labels(label.OrderBy().NameAsc(), label.Offset(1)))
	is.NoErr(err)
	is.Equal(pluck(cards[0].Labels, name), []string{"feature"})
	is.Equal(cards[1].Labels, []*pogo.Label{})
}

// errors say which include failed
func TestIncludeError(t *testing.T) {
	is := is.New(t)
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	// Postgres rejects text that isn't UTF-8
	_, err := org.FindMany(t.Context(), db, org.Include().Projects(project.Include().Lanes(lane.Where().Name("\xff"))))
	is.True(err != nil)
	is.True(strings.HasPrefix(err.Error(), `pogo: unable to find org: include Org.Projects: include Project.Lanes: ERROR: invalid byte sequence for encoding "UTF8"`))
}

// negative limits and offsets in an include don't panic
func TestIncludeLimitNegative(t *testing.T) {
	is := is.New(t)
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	cards, err := card.FindMany(t.Context(), db, card.OrderBy().IDAsc(), card.Include().
		Labels(label.Offset(-1)).      //pogo:ignore testing a negative offset
		CardsByParent(card.Limit(-1))) //pogo:ignore testing a negative limit
	is.NoErr(err)
	is.Equal(len(cards[0].Labels), 2)
	is.Equal(cards[0].CardsByParent, []*pogo.Card{})
	cards, err = card.FindMany(t.Context(), db, card.OrderBy().IDAsc(), card.Include().Labels(label.Limit(-1))) //pogo:ignore testing a negative limit
	is.NoErr(err)
	is.Equal(cards[0].Labels, []*pogo.Label{})
}

// begin a transaction that's rolled back when the test ends
func begin(t testing.TB, db *testDB) pgx.Tx {
	t.Helper()
	tx, err := db.Begin(t.Context())
	is.New(t).NoErr(err)
	t.Cleanup(func() { tx.Rollback(context.Background()) })
	return tx
}

// isLocked is true if the error is because a row was locked by another
// transaction and the lock didn't wait
func isLocked(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "55P03"
}

func TestLock(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	tx := begin(t, db)
	db.queries = nil
	found, err := project.Find(ctx, tx, project.OrderBy().IDAsc(), project.ForUpdate())
	is.NoErr(err)
	is.Equal(found.Slug, "api")
	is.Equal(db.queries, []string{`SELECT "id", "org_id", "slug" FROM "public"."projects" ORDER BY "id" ASC LIMIT $1 FOR UPDATE`})
	// another transaction can't lock the row without waiting
	other := begin(t, db)
	_, err = project.FindByID(ctx, other, found.ID, project.ForUpdate().NoWait())
	is.True(isLocked(err))
	other.Rollback(ctx)
	// or skips it
	other = begin(t, db)
	next, err := project.Find(ctx, other, project.OrderBy().IDAsc(), project.ForUpdate().SkipLocked())
	is.NoErr(err)
	is.Equal(next.Slug, "web")
	// the lock is held until the transaction ends
	is.NoErr(tx.Rollback(ctx))
	_, err = project.FindByID(ctx, begin(t, db), found.ID, project.ForUpdate().NoWait())
	is.NoErr(err)
}

// a connection from the pool that's in a transaction begun with SQL is used as
// is, so includes don't roll back its writes and rows can be locked
func TestPoolConnInTransaction(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	conn, err := db.Acquire(ctx)
	is.NoErr(err)
	defer conn.Release()
	_, err = conn.Exec(ctx, "BEGIN")
	is.NoErr(err)
	defer conn.Exec(context.Background(), "ROLLBACK")
	created, err := org.Create(ctx, conn, org.New().Name("acme"))
	is.NoErr(err)
	_, err = org.FindMany(ctx, conn, org.Include().Projects())
	is.NoErr(err)
	_, err = org.FindByID(ctx, conn, created.ID, org.ForUpdate())
	is.NoErr(err)
}

// an update without columns locks the row until the transaction ends, like
// any other update
func TestLockUpdateWithoutColumns(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	tx := begin(t, db)
	found, err := project.UpdateByID(ctx, tx, 1, project.New()) //pogo:ignore testing an input without columns
	is.NoErr(err)
	is.Equal(found.Slug, "api")
	_, err = project.FindByID(ctx, begin(t, db), found.ID, project.ForUpdate().NoWait())
	is.True(isLocked(err))
}

func TestLockStrengths(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	tx := begin(t, db)
	tests := []struct {
		lock   *project.Lock
		expect string
	}{
		{project.ForUpdate(), `FOR UPDATE`},
		{project.ForNoKeyUpdate(), `FOR NO KEY UPDATE`},
		{project.ForShare(), `FOR SHARE`},
		{project.ForKeyShare(), `FOR KEY SHARE`},
		{project.ForUpdate().NoWait(), `FOR UPDATE NOWAIT`},
		{project.ForNoKeyUpdate().SkipLocked(), `FOR NO KEY UPDATE SKIP LOCKED`},
		{project.ForShare().SkipLocked().NoWait(), `FOR SHARE NOWAIT`},
		{project.ForKeyShare().NoWait(), `FOR KEY SHARE NOWAIT`},
	}
	for _, test := range tests {
		db.queries = nil
		projects, err := project.FindMany(ctx, tx, project.Where().Slug("api"), test.lock)
		is.NoErr(err)
		is.Equal(len(projects), 1)
		is.Equal(db.queries, []string{`SELECT "id", "org_id", "slug" FROM "public"."projects" WHERE "slug" = $1 ` + test.expect})
	}
	// the last lock is used
	db.queries = nil
	_, err := project.FindMany(ctx, tx, project.ForShare(), project.ForUpdate())
	is.NoErr(err)
	is.Equal(db.queries, []string{`SELECT "id", "org_id", "slug" FROM "public"."projects" FOR UPDATE`})
}

// locks are released at the end of a statement outside a transaction, so
// they need one
func TestLockNeedsTransaction(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	_, err := project.FindByID(ctx, db, 1, project.ForUpdate())
	is.Equal(err.Error(), `pogo: unable to find project: FOR UPDATE needs a transaction`)
	_, err = project.FindMany(ctx, db, project.ForKeyShare().SkipLocked())
	is.Equal(err.Error(), `pogo: unable to find project: FOR KEY SHARE SKIP LOCKED needs a transaction`)
	url, err := getUrl()
	is.NoErr(err)
	conn, err := pgx.Connect(ctx, url)
	is.NoErr(err)
	defer conn.Close(context.Background())
	_, err = project.FindByID(ctx, conn, 1, project.ForUpdate())
	is.Equal(err.Error(), `pogo: unable to find project: FOR UPDATE needs a transaction`)
	// a connection can be in a transaction begun with SQL
	_, err = conn.Exec(ctx, `BEGIN`)
	is.NoErr(err)
	_, err = project.FindByID(ctx, conn, 1, project.ForUpdate())
	is.NoErr(err)
	_, err = conn.Exec(ctx, `ROLLBACK`)
	is.NoErr(err)
}

// locks in includes lock the included rows
func TestLockInclude(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	tx := begin(t, db)
	db.queries = nil
	acme, err := org.FindByID(ctx, tx, 1, org.ForUpdate(), org.Include().Projects(project.OrderBy().IDAsc(), project.ForUpdate()))
	is.NoErr(err)
	is.Equal(len(acme.Projects), 2)
	// the includes run in the transaction, not a snapshot
	is.Equal(db.queries, []string{
		`SELECT "id", "name" FROM "public"."orgs" WHERE "id" = $1 FOR UPDATE`,
		`SELECT "id", "org_id", "slug" FROM "public"."projects" WHERE "org_id" = ANY($1) ORDER BY "id" ASC FOR UPDATE`,
	})
	other := begin(t, db)
	_, err = project.FindByID(ctx, other, 2, project.ForUpdate().NoWait())
	is.True(isLocked(err))
	// includes outside a transaction read a snapshot, which can't lock rows
	_, err = org.FindMany(ctx, db, org.Include().Projects(project.ForUpdate()))
	is.Equal(err.Error(), `pogo: unable to find org: include Org.Projects: FOR UPDATE needs a transaction`)
}

// a lock can't lock the rows of each parent, which are numbered with a limit
// or offset
func TestLockIncludeLimit(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	tx := begin(t, db)
	_, err := org.FindMany(ctx, tx, org.Include().Projects(project.OrderBy().IDAsc(), project.Limit(1), project.ForUpdate()))
	is.Equal(err.Error(), `pogo: unable to find org: include Org.Projects: FOR UPDATE can't lock rows with a limit or offset in an include`)
	_, err = card.FindMany(ctx, tx, card.Include().Labels(label.OrderBy().IDAsc(), label.Offset(1), label.ForShare()))
	is.Equal(err.Error(), `pogo: unable to find card: include Card.Labels: FOR SHARE can't lock rows with a limit or offset in an include`)
	// the rows found can be limited
	_, err = org.FindMany(ctx, tx, org.Limit(1), org.ForUpdate(), org.Include().Projects(project.ForUpdate()))
	is.NoErr(err)
}

// skipped rows in an include would look like they don't exist
func TestLockIncludeSkipLocked(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	tx := begin(t, db)
	_, err := project.FindMany(ctx, tx, project.Include().Org(org.ForUpdate().SkipLocked()))
	is.Equal(err.Error(), `pogo: unable to find project: include Project.Org: FOR UPDATE SKIP LOCKED can't skip rows in an include`)
	_, err = card.FindMany(ctx, tx, card.Include().Labels(label.ForShare().SkipLocked()))
	is.Equal(err.Error(), `pogo: unable to find card: include Card.Labels: FOR SHARE SKIP LOCKED can't skip rows in an include`)
	// the rows found can be skipped, and their includes wait instead
	_, err = project.FindMany(ctx, tx, project.ForUpdate().SkipLocked(), project.Include().Org(org.ForUpdate().NoWait()))
	is.NoErr(err)
}

// many to many includes lock the included rows, but not the join table's
func TestLockManyToMany(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "orgs", "labels")
	createOrgs(t, db)
	tx := begin(t, db)
	db.queries = nil
	cards, err := card.FindMany(ctx, tx, card.OrderBy().IDAsc(), card.Include().Labels(label.OrderBy().NameAsc(), label.ForUpdate()))
	is.NoErr(err)
	is.Equal(len(cards[0].Labels), 2)
	is.Equal(db.queries, []string{
		`SELECT "id", "lane_id", "parent_id", "title" FROM "public"."cards" ORDER BY "id" ASC`,
		`SELECT "card_id", "label_id" FROM "public"."cards_labels" WHERE "card_id" = ANY($1)`,
		`SELECT "id", "name" FROM "public"."labels" WHERE "id" = ANY($1) ORDER BY "name" ASC FOR UPDATE`,
	})
	other := begin(t, db)
	_, err = cardlabel.FindMany(ctx, other, cardlabel.ForUpdate().NoWait())
	is.NoErr(err)
	_, err = label.FindByID(ctx, other, 1, label.ForUpdate().NoWait())
	is.True(isLocked(err))
}
