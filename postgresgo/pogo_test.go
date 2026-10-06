package postgresgo_test

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/matryer/is"
	"github.com/matthewmueller/pogo/postgresgo/internal/pogo"
)

// testDB is a connection to the test database that records its queries
type testDB struct {
	*pgxpool.Pool
	queries []string
	batches int
}

var _ pgx.QueryTracer = (*testDB)(nil)

func (db *testDB) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	db.queries = append(db.queries, data.SQL)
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
	team, err := pogo.Teams.Create(t.Context(), db, pogo.Teams.New().
		Token(10).
		TeamName("jack").
		Scope([]string{"chat", "bot"}).
		Email("jack@example.com").
		NullableStripeID(nil),
	)
	is.NoErr(err)
	is.Equal(team.ID, 1)
	is.Equal(team.Token, 10)
	is.Equal(team.TeamName, "jack")
	is.Equal(team.Scope, []string{"chat", "bot"})
	is.Equal(*team.Email, "jack@example.com")
	is.Equal(team.StripeID, nil)
	// defaults
	is.Equal(team.Active, true)
	is.Equal(team.FreeTeammates, 4)
	is.Equal(team.CostPerUser, 1)
}

func TestCreateDefaultValues(t *testing.T) {
	is := is.New(t)
	db := connect(t, "frame_gotos")
	frameGoto, err := pogo.FrameGotos.Create(t.Context(), db, pogo.FrameGotos.New())
	is.NoErr(err)
	is.Equal(frameGoto.ID, 1)
}

func TestCreateUniqueViolation(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	_, err := pogo.Teams.Create(t.Context(), db, pogo.Teams.New().Token(10).TeamName("jack"))
	is.NoErr(err)
	_, err = pogo.Teams.Create(t.Context(), db, pogo.Teams.New().Token(10).TeamName("jill"))
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	is.True(ok)
	is.Equal(pgErr.Code, "23505")
}

func TestCreateMany(t *testing.T) {
	is := is.New(t)
	db := connect(t, "crons")
	crons, err := pogo.Crons.CreateMany(t.Context(), db,
		pogo.Crons.New().Job("standup").Frequency("daily"),
		pogo.Crons.New().Job("report"),
	)
	is.NoErr(err)
	is.Equal(db.queries, []string{`INSERT INTO "crons" ("job", "frequency") VALUES ($1, $2), ($3, DEFAULT) RETURNING "id", "job", "frequency"`})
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
	teams, err := pogo.Teams.CreateMany(t.Context(), db,
		pogo.Teams.New().Token(1).TeamName("jack").Active(false),
		pogo.Teams.New().Token(2).TeamName("jill"),
	)
	is.NoErr(err)
	is.Equal(len(teams), 2)
	is.Equal(teams[0].Active, false)
	is.Equal(teams[1].Active, true) // DEFAULT, not NULL
}

func TestCreateManyDefaultValues(t *testing.T) {
	is := is.New(t)
	db := connect(t, "frame_gotos")
	frameGotos, err := pogo.FrameGotos.CreateMany(t.Context(), db, pogo.FrameGotos.New(), pogo.FrameGotos.New())
	is.NoErr(err)
	is.Equal(db.queries, []string{`INSERT INTO "frame_gotos" ("id") VALUES (DEFAULT), (DEFAULT) RETURNING "id"`})
	is.Equal(len(frameGotos), 2)
	is.Equal(frameGotos[0].ID, 1)
	is.Equal(frameGotos[1].ID, 2)
}

func TestCreateManyEmpty(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	crons, err := pogo.Crons.CreateMany(t.Context(), db)
	is.NoErr(err)
	is.Equal(len(db.queries), 0)
	is.Equal(crons, []*pogo.Cron{})
}

func TestCreateEnum(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	team, err := pogo.Teams.Create(t.Context(), db, pogo.Teams.New().Token(10).TeamName("jack"))
	is.NoErr(err)
	teammate, err := pogo.Teammates.Create(t.Context(), db, pogo.Teammates.New().
		TeamID(team.ID).
		SlackID("U1").
		Username("alice").
		Timezone("UTC"),
	)
	is.NoErr(err)
	standup, err := pogo.Standups.Create(t.Context(), db, pogo.Standups.New().
		TeamID(team.ID).
		Name("daily").
		Channel("C1").
		Time("09:00").
		Timezone("UTC"),
	)
	is.NoErr(err)
	report, err := pogo.Reports.Create(t.Context(), db, pogo.Reports.New().
		TeammateID(teammate.ID).
		StandupID(standup.ID).
		Status(pogo.ReportStatusComplete),
	)
	is.NoErr(err)
	is.Equal(report.Status, pogo.ReportStatusComplete)
	is.Equal(report.PostID, nil)
	// defaults to ASKED
	report, err = pogo.Reports.Create(t.Context(), db, pogo.Reports.New().
		TeammateID(teammate.ID).
		StandupID(standup.ID),
	)
	is.NoErr(err)
	is.Equal(report.Status, pogo.ReportStatusAsked)
}

func TestCreateTypes(t *testing.T) {
	is := is.New(t)
	db := connect(t, "convos", "exercises", "hosts", "sessions")

	// jsonb
	convo, err := pogo.Convos.Create(t.Context(), db, pogo.Convos.New().
		User("alice").
		State(json.RawMessage(`{"step":1}`)).
		TTL(60),
	)
	is.NoErr(err)
	is.Equal(string(convo.State), `{"step": 1}`)
	is.Equal(*convo.TTL, 60)

	// decimal
	exercise, err := pogo.Exercises.Create(t.Context(), db, pogo.Exercises.New().Distance(1.5))
	is.NoErr(err)
	is.Equal(exercise.Distance, 1.5)

	// bigserial and timestamps
	crawledAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	host, err := pogo.Hosts.Create(t.Context(), db, pogo.Hosts.New().
		Name("example.com").
		CrawledAt(crawledAt),
	)
	is.NoErr(err)
	is.Equal(host.ID, int64(1))
	is.True(host.CrawledAt.Equal(crawledAt))
	is.True(!host.CreatedAt.IsZero())

	// bytea and bigint
	session, err := pogo.Sessions.Create(t.Context(), db, pogo.Sessions.New().
		ID("abc").
		Data([]byte("hello")).
		Expiry(42),
	)
	is.NoErr(err)
	is.Equal(session.Data, []byte("hello"))
	is.Equal(session.Expiry, int64(42))
}

// model embeds the table to pick up its methods
type model struct {
	pogo.CronsTable
}

func TestCreateEmbedded(t *testing.T) {
	is := is.New(t)
	db := connect(t, "crons")
	crons := &model{}
	cron, err := crons.Create(t.Context(), db, crons.New().Job("standup"))
	is.NoErr(err)
	is.Equal(cron.Job, "standup")
}

func TestCreateCollisions(t *testing.T) {
	is := is.New(t)
	db := connect(t, "inputs")
	input, err := pogo.Inputs.Create(t.Context(), db, pogo.Inputs.New().
		In("in").
		Columns("columns").
		Values("values").
		Set("set").
		Row("row").
		NullableValue(nil),
	)
	is.NoErr(err)
	is.Equal(input.ID, 1)
	is.Equal(*input.In, "in")
	is.Equal(*input.Columns, "columns")
	is.Equal(*input.Values, "values")
	is.Equal(*input.Set, "set")
	is.Equal(*input.Row, "row")
	is.Equal(input.Value, nil)
}

// createTeams creates teams named jack, jill and john with tokens 1, 2 and 3.
// Only jill has an email.
func createTeams(t testing.TB, db *testDB) []*pogo.Team {
	t.Helper()
	is := is.New(t)
	teams, err := pogo.Teams.CreateMany(t.Context(), db,
		pogo.Teams.New().Token(1).TeamName("jack").Scope([]string{"chat"}),
		pogo.Teams.New().Token(2).TeamName("jill").Email("jill@example.com").Scope([]string{"chat", "bot"}).Active(false),
		pogo.Teams.New().Token(3).TeamName("john"),
	)
	is.NoErr(err)
	db.queries = nil
	return teams
}

func names(teams []*pogo.Team) (names []string) {
	for _, team := range teams {
		names = append(names, team.TeamName)
	}
	return names
}

func TestFind(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	team, err := pogo.Teams.Find(t.Context(), db, pogo.Teams.Where().TeamName("jill"))
	is.NoErr(err)
	is.Equal(team.Token, 2)
	is.Equal(db.queries, []string{`SELECT "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user" FROM "teams" WHERE "team_name" = $1 LIMIT $2`})
	// first by order
	team, err = pogo.Teams.Find(t.Context(), db, pogo.Teams.Order().TokenDesc())
	is.NoErr(err)
	is.Equal(team.TeamName, "john")
	// not found
	team, err = pogo.Teams.Find(t.Context(), db, pogo.Teams.Where().TeamName("jim"))
	is.True(pogo.IsNotFound(err))
	is.Equal(err.Error(), "pogo: team not found")
	is.Equal(team, nil)
}

func TestFindBy(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams", "variables")
	teams := createTeams(t, db)
	// primary key
	team, err := pogo.Teams.FindByID(t.Context(), db, teams[1].ID)
	is.NoErr(err)
	is.Equal(team.TeamName, "jill")
	// unique
	team, err = pogo.Teams.FindByToken(t.Context(), db, 3)
	is.NoErr(err)
	is.Equal(team.TeamName, "john")
	_, err = pogo.Teams.FindByToken(t.Context(), db, 4)
	is.True(pogo.IsNotFound(err))
	// composite primary key and unique
	_, err = pogo.Variables.Create(t.Context(), db, pogo.Variables.New().Name("app").Key("port").Value("3000").Email("a@example.com").Count(1))
	is.NoErr(err)
	variable, err := pogo.Variables.FindByNameAndKey(t.Context(), db, "app", "port")
	is.NoErr(err)
	is.Equal(variable.Value, "3000")
	variable, err = pogo.Variables.FindByValueAndEmail(t.Context(), db, "3000", "a@example.com")
	is.NoErr(err)
	is.Equal(variable.Key, "port")
}

func TestFindMany(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	// everything
	teams, err := pogo.Teams.FindMany(t.Context(), db, pogo.Teams.Where(), pogo.Teams.Order().TokenAsc())
	is.NoErr(err)
	is.Equal(names(teams), []string{"jack", "jill", "john"})
	// filters are combined with AND, and params are numbered in order
	db.queries = nil
	teams, err = pogo.Teams.FindMany(t.Context(), db,
		pogo.Teams.Where().TeamNameStartsWith("j").TokenGt(1),
		pogo.Teams.Order().TeamNameDesc(),
	)
	is.NoErr(err)
	is.Equal(names(teams), []string{"john", "jill"})
	is.Equal(db.queries, []string{`SELECT "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user" FROM "teams" WHERE "team_name" LIKE $1 || '%' AND "token" > $2 ORDER BY "team_name" DESC`})
	// no matches
	teams, err = pogo.Teams.FindMany(t.Context(), db, pogo.Teams.Where().TeamName("jim"))
	is.NoErr(err)
	is.Equal(teams, []*pogo.Team{})
}

func TestWhere(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	find := func(where *pogo.TeamsWhere) []string {
		t.Helper()
		teams, err := pogo.Teams.FindMany(t.Context(), db, where, pogo.Teams.Order().TokenAsc())
		is.NoErr(err)
		return names(teams)
	}
	where := pogo.Teams.Where
	// strings
	is.Equal(find(where().TeamNameNot("jack")), []string{"jill", "john"})
	is.Equal(find(where().TeamNameContains("i")), []string{"jill"})
	is.Equal(find(where().TeamNameNotContains("i")), []string{"jack", "john"})
	is.Equal(find(where().TeamNameEndsWith("hn")), []string{"john"})
	is.Equal(find(where().TeamNameNotStartsWith("jo")), []string{"jack", "jill"})
	is.Equal(find(where().TeamNameIn("jack", "john")), []string{"jack", "john"})
	is.Equal(find(where().TeamNameNotIn("jack", "john")), []string{"jill"})
	is.Equal(find(where().TeamNameIn()), nil)
	is.Equal(find(where().TeamNameNotIn()), []string{"jack", "jill", "john"})
	// numbers
	is.Equal(find(where().TokenLt(2)), []string{"jack"})
	is.Equal(find(where().TokenLte(2)), []string{"jack", "jill"})
	is.Equal(find(where().TokenGte(2)), []string{"jill", "john"})
	is.Equal(find(where().TokenIn(1, 3)), []string{"jack", "john"})
	// booleans
	is.Equal(find(where().Active(false)), []string{"jill"})
	is.Equal(find(where().ActiveNot(false)), []string{"jack", "john"})
	// nullable
	email := "jill@example.com"
	is.Equal(find(where().NullableEmail(nil)), []string{"jack", "john"})
	is.Equal(find(where().NullableEmailNot(nil)), []string{"jill"})
	is.Equal(find(where().NullableEmail(&email)), []string{"jill"})
	is.Equal(find(where().Email(email)), []string{"jill"})
	// arrays
	is.Equal(find(where().ScopeAll([]string{"chat", "bot"})), []string{"jill"})
	is.Equal(find(where().ScopeAny([]string{"bot", "voice"})), []string{"jill"})
	is.Equal(find(where().ScopeNotAny([]string{"bot"})), []string{"jack", "john"})
	is.Equal(find(where().Scope([]string{"chat"})), []string{"jack"})
}

func TestWhereTypes(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams", "convos", "hosts", "sessions")
	// enums
	team, err := pogo.Teams.Create(t.Context(), db, pogo.Teams.New().Token(10).TeamName("jack"))
	is.NoErr(err)
	teammate, err := pogo.Teammates.Create(t.Context(), db, pogo.Teammates.New().TeamID(team.ID).SlackID("U1").Username("alice").Timezone("UTC"))
	is.NoErr(err)
	standup, err := pogo.Standups.Create(t.Context(), db, pogo.Standups.New().TeamID(team.ID).Name("daily").Channel("C1").Time("09:00").Timezone("UTC"))
	is.NoErr(err)
	_, err = pogo.Reports.CreateMany(t.Context(), db,
		pogo.Reports.New().TeammateID(teammate.ID).StandupID(standup.ID).Status(pogo.ReportStatusComplete),
		pogo.Reports.New().TeammateID(teammate.ID).StandupID(standup.ID).Status(pogo.ReportStatusSkip),
	)
	is.NoErr(err)
	reports, err := pogo.Reports.FindMany(t.Context(), db, pogo.Reports.Where().Status(pogo.ReportStatusSkip))
	is.NoErr(err)
	is.Equal(len(reports), 1)
	reports, err = pogo.Reports.FindMany(t.Context(), db, pogo.Reports.Where().StatusIn(pogo.ReportStatusSkip, pogo.ReportStatusComplete))
	is.NoErr(err)
	is.Equal(len(reports), 2)
	// jsonb
	_, err = pogo.Convos.Create(t.Context(), db, pogo.Convos.New().User("alice").State(json.RawMessage(`{"step":1}`)))
	is.NoErr(err)
	convo, err := pogo.Convos.Find(t.Context(), db, pogo.Convos.Where().State(json.RawMessage(`{"step": 1}`)))
	is.NoErr(err)
	is.Equal(convo.User, "alice")
	// timestamps
	crawledAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	_, err = pogo.Hosts.Create(t.Context(), db, pogo.Hosts.New().Name("example.com").CrawledAt(crawledAt))
	is.NoErr(err)
	_, err = pogo.Hosts.Find(t.Context(), db, pogo.Hosts.Where().CrawledAtGt(crawledAt.Add(-time.Hour)))
	is.NoErr(err)
	_, err = pogo.Hosts.Find(t.Context(), db, pogo.Hosts.Where().CrawledAtGt(crawledAt))
	is.True(pogo.IsNotFound(err))
	// bytes
	_, err = pogo.Sessions.Create(t.Context(), db, pogo.Sessions.New().ID("abc").Data([]byte("hello")).Expiry(42))
	is.NoErr(err)
	session, err := pogo.Sessions.Find(t.Context(), db, pogo.Sessions.Where().Data([]byte("hello")))
	is.NoErr(err)
	is.Equal(session.ID, "abc")
}

func TestUpdate(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	teams, err := pogo.Teams.UpdateMany(t.Context(), db, pogo.Teams.New().TeamName("jane").NullableEmail(nil), pogo.Teams.Where().TeamName("jill"))
	is.NoErr(err)
	is.Equal(len(teams), 1)
	is.Equal(teams[0].TeamName, "jane")
	is.Equal(teams[0].Email, nil)
	is.Equal(teams[0].Token, 2)
	// set params come before the where params
	is.Equal(db.queries, []string{`UPDATE "teams" SET "team_name" = $1, "email" = $2 WHERE "team_name" = $3 RETURNING "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user"`})
	// nothing to update
	_, err = pogo.Teams.UpdateMany(t.Context(), db, pogo.Teams.New(), pogo.Teams.Where().TeamName("jane"))
	is.Equal(err.Error(), "pogo: unable to update team: no columns to update")
}

func TestUpdateBy(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	teams := createTeams(t, db)
	team, err := pogo.Teams.UpdateByID(t.Context(), db, teams[0].ID, pogo.Teams.New().Active(false))
	is.NoErr(err)
	is.Equal(team.TeamName, "jack")
	is.Equal(team.Active, false)
	team, err = pogo.Teams.UpdateByToken(t.Context(), db, 3, pogo.Teams.New().FreeTeammates(10))
	is.NoErr(err)
	is.Equal(team.TeamName, "john")
	is.Equal(team.FreeTeammates, 10)
	_, err = pogo.Teams.UpdateByToken(t.Context(), db, 4, pogo.Teams.New().FreeTeammates(10))
	is.True(pogo.IsNotFound(err))
}

func TestUpdateMany(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	teams, err := pogo.Teams.UpdateMany(t.Context(), db, pogo.Teams.New().CostPerUser(5), pogo.Teams.Where().TokenIn(1, 3))
	is.NoErr(err)
	is.Equal(len(teams), 2)
	is.Equal(teams[0].CostPerUser, 5)
	is.Equal(teams[1].CostPerUser, 5)
	team, err := pogo.Teams.FindByToken(t.Context(), db, 2)
	is.NoErr(err)
	is.Equal(team.CostPerUser, 1)
	// no matches
	teams, err = pogo.Teams.UpdateMany(t.Context(), db, pogo.Teams.New().CostPerUser(5), pogo.Teams.Where().Token(4))
	is.NoErr(err)
	is.Equal(teams, []*pogo.Team{})
}

func TestDelete(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	teams := createTeams(t, db)
	team, err := pogo.Teams.DeleteByToken(t.Context(), db, 1)
	is.NoErr(err)
	is.Equal(team.TeamName, "jack")
	is.Equal(db.queries, []string{`DELETE FROM "teams" WHERE "token" = $1 RETURNING "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user"`})
	team, err = pogo.Teams.DeleteByID(t.Context(), db, teams[1].ID)
	is.NoErr(err)
	is.Equal(team.TeamName, "jill")
	_, err = pogo.Teams.DeleteByID(t.Context(), db, teams[1].ID)
	is.True(pogo.IsNotFound(err))
	remaining, err := pogo.Teams.FindMany(t.Context(), db)
	is.NoErr(err)
	is.Equal(names(remaining), []string{"john"})
}

func TestDeleteMany(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	teams, err := pogo.Teams.DeleteMany(t.Context(), db, pogo.Teams.Where().TokenGte(2))
	is.NoErr(err)
	is.Equal(len(teams), 2)
	is.Equal(db.queries, []string{`DELETE FROM "teams" WHERE "token" >= $1 RETURNING "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user"`})
	remaining, err := pogo.Teams.FindMany(t.Context(), db)
	is.NoErr(err)
	is.Equal(names(remaining), []string{"jack"})
}

func TestUpsert(t *testing.T) {
	is := is.New(t)
	db := connect(t, "crons")
	// creates
	cron, err := pogo.Crons.UpsertByJob(t.Context(), db, pogo.Crons.New().Job("standup").Frequency("daily"))
	is.NoErr(err)
	is.Equal(cron.Job, "standup")
	is.Equal(db.queries, []string{`INSERT INTO "crons" ("job", "frequency") VALUES ($1, $2) ON CONFLICT ("job") DO UPDATE SET "job" = excluded."job", "frequency" = excluded."frequency" RETURNING "id", "job", "frequency"`})
	// updates the set columns
	updated, err := pogo.Crons.UpsertByJob(t.Context(), db, pogo.Crons.New().Job("standup").Frequency("weekly"))
	is.NoErr(err)
	is.Equal(updated.ID, cron.ID)
	is.Equal(*updated.Frequency, "weekly")
	crons, err := pogo.Crons.FindMany(t.Context(), db)
	is.NoErr(err)
	is.Equal(len(crons), 1)
	// the input must set the key
	db.queries = nil
	_, err = pogo.Crons.UpsertByJob(t.Context(), db, pogo.Crons.New().Frequency("daily"))
	is.Equal(err.Error(), `pogo: unable to upsert cron: missing "job"`)
	is.Equal(len(db.queries), 0)
	// keys the database generates can't be upserted by
	_, ok := reflect.TypeOf(pogo.Crons).MethodByName("UpsertByID")
	is.True(!ok)
}

func TestUpsertBy(t *testing.T) {
	is := is.New(t)
	db := connect(t, "variables")
	// composite primary key
	_, err := pogo.Variables.UpsertByNameAndKey(t.Context(), db, pogo.Variables.New().Name("app").Key("port").Value("3000").Email("a@example.com").Count(1))
	is.NoErr(err)
	variable, err := pogo.Variables.UpsertByNameAndKey(t.Context(), db, pogo.Variables.New().Name("app").Key("port").Value("4000").Email("a@example.com").Count(2))
	is.NoErr(err)
	is.Equal(variable.Value, "4000")
	is.Equal(variable.Count, 2)
	// every column of the key must be set
	_, err = pogo.Variables.UpsertByNameAndKey(t.Context(), db, pogo.Variables.New().Name("app").Value("4000").Email("a@example.com").Count(2))
	is.Equal(err.Error(), `pogo: unable to upsert variable: missing "key"`)
	// unique constraint
	variable, err = pogo.Variables.UpsertByValueAndEmail(t.Context(), db, pogo.Variables.New().Value("4000").Email("a@example.com").Name("app").Key("port").Count(3))
	is.NoErr(err)
	is.Equal(variable.Count, 3)
}

func TestLimit(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	order := pogo.Teams.Order().TokenAsc()
	teams, err := pogo.Teams.FindMany(t.Context(), db, pogo.Teams.Where().TokenGt(0), order, pogo.Teams.Limit(2), pogo.Teams.Offset(1))
	is.NoErr(err)
	is.Equal(names(teams), []string{"jill", "john"})
	is.Equal(db.queries, []string{`SELECT "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user" FROM "teams" WHERE "token" > $1 ORDER BY "token" ASC LIMIT $2 OFFSET $3`})
	// pages
	teams, err = pogo.Teams.FindMany(t.Context(), db, order, pogo.Teams.Limit(2))
	is.NoErr(err)
	is.Equal(names(teams), []string{"jack", "jill"})
	teams, err = pogo.Teams.FindMany(t.Context(), db, order, pogo.Teams.Limit(2), pogo.Teams.Offset(2))
	is.NoErr(err)
	is.Equal(names(teams), []string{"john"})
	// the last limit is used
	db.queries = nil
	teams, err = pogo.Teams.FindMany(t.Context(), db, order, pogo.Teams.Limit(1), pogo.Teams.Limit(2))
	is.NoErr(err)
	is.Equal(names(teams), []string{"jack", "jill"})
	is.Equal(db.queries, []string{`SELECT "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user" FROM "teams" ORDER BY "token" ASC LIMIT $1`})
	// find always limits to 1, but uses the offset
	team, err := pogo.Teams.Find(t.Context(), db, order, pogo.Teams.Limit(10), pogo.Teams.Offset(1))
	is.NoErr(err)
	is.Equal(team.TeamName, "jill")
}

func TestUpdateDeleteLimit(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "teams")
	createTeams(t, db)
	// UPDATE and DELETE don't support ORDER BY, LIMIT or OFFSET
	_, err := pogo.Teams.UpdateMany(ctx, db, pogo.Teams.New().CostPerUser(5), pogo.Teams.Order().TokenAsc(), pogo.Teams.Limit(2))
	is.Equal(err.Error(), "pogo: unable to update team: ORDER BY, LIMIT and OFFSET aren't supported")
	_, err = pogo.Teams.DeleteMany(ctx, db, pogo.Teams.Offset(1))
	is.Equal(err.Error(), "pogo: unable to delete team: ORDER BY, LIMIT and OFFSET aren't supported")
	// nothing ran
	is.Equal(len(db.queries), 0)
	teams, err := pogo.Teams.FindMany(ctx, db, pogo.Teams.Where().CostPerUser(5))
	is.NoErr(err)
	is.Equal(len(teams), 0)
}

// conditions from another table don't compile
func TestCrossTableConditions(t *testing.T) {
	is := is.New(t)
	out, err := exec.CommandContext(t.Context(), "go", "vet", "./testdata/crosstable").CombinedOutput()
	is.True(err != nil)
	is.True(strings.Contains(string(out), `*pogo.CronsWhere does not implement pogo.condition[pogo.TeamsTable]`))
}

func TestConditions(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	// build the conditions dynamically
	conds := []pogo.TeamsCondition{pogo.Teams.Order().TokenAsc()}
	if paginate := true; paginate {
		conds = append(conds, pogo.Teams.Limit(1), pogo.Teams.Offset(1))
	}
	teams, err := pogo.Teams.FindMany(t.Context(), db, conds...)
	is.NoErr(err)
	is.Equal(names(teams), []string{"jill"})
}

func TestOrder(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	teams, err := pogo.Teams.FindMany(t.Context(), db, pogo.Teams.Order().ActiveAsc().TokenDesc())
	is.NoErr(err)
	is.Equal(names(teams), []string{"jill", "john", "jack"})
	is.Equal(db.queries, []string{`SELECT "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user" FROM "teams" ORDER BY "active" ASC, "token" DESC`})
	teams, err = pogo.Teams.FindMany(t.Context(), db, pogo.Teams.Order().ActiveDesc().TeamNameAsc())
	is.NoErr(err)
	is.Equal(names(teams), []string{"jack", "john", "jill"})
}

func TestOrderNulls(t *testing.T) {
	is := is.New(t)
	db := connect(t, "teams")
	createTeams(t, db)
	// only jill has an email
	teams, err := pogo.Teams.FindMany(t.Context(), db, pogo.Teams.Order().EmailAscNullsFirst().TokenAsc())
	is.NoErr(err)
	is.Equal(names(teams), []string{"jack", "john", "jill"})
	is.Equal(db.queries, []string{`SELECT "id", "token", "team_name", "scope", "email", "stripe_id", "active", "free_teammates", "cost_per_user" FROM "teams" ORDER BY "email" ASC NULLS FIRST, "token" ASC`})
	teams, err = pogo.Teams.FindMany(t.Context(), db, pogo.Teams.Order().EmailDescNullsLast().TokenAsc())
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
	host, err := pogo.Hosts.UpsertWithByName(ctx, db,
		pogo.Hosts.New().Name("example.com").CreatedAt(created).UpdatedAt(created),
		pogo.Hosts.New().UpdatedAt(created),
	)
	is.NoErr(err)
	is.True(host.CreatedAt.Equal(created))
	// updates only updated_at
	db.queries = nil
	host, err = pogo.Hosts.UpsertWithByName(ctx, db,
		pogo.Hosts.New().Name("example.com").CreatedAt(updated).UpdatedAt(updated),
		pogo.Hosts.New().UpdatedAt(updated),
	)
	is.NoErr(err)
	is.True(host.CreatedAt.Equal(created))
	is.True(host.UpdatedAt.Equal(updated))
	is.Equal(db.queries, []string{`INSERT INTO "hosts" ("name", "created_at", "updated_at") VALUES ($1, $2, $3) ON CONFLICT ("name") DO UPDATE SET "updated_at" = $4 RETURNING "id", "name", "created_at", "updated_at", "crawl_key", "crawled_at"`})
	// the update's values can differ from the created ones
	_, err = pogo.Crons.Create(ctx, db, pogo.Crons.New().Job("standup").Frequency("daily"))
	is.NoErr(err)
	cron, err := pogo.Crons.UpsertWithByJob(ctx, db, pogo.Crons.New().Job("standup").Frequency("monthly"), pogo.Crons.New().Frequency("weekly"))
	is.NoErr(err)
	is.Equal(*cron.Frequency, "weekly")
}

func TestFindOrCreate(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "crons", "variables")
	// creates
	cron, err := pogo.Crons.FindOrCreateByJob(ctx, db, pogo.Crons.New().Job("standup").Frequency("daily"))
	is.NoErr(err)
	is.Equal(*cron.Frequency, "daily")
	// finds the existing row without changing it
	db.queries = nil
	found, err := pogo.Crons.FindOrCreateByJob(ctx, db, pogo.Crons.New().Job("standup").Frequency("weekly"))
	is.NoErr(err)
	is.Equal(found.ID, cron.ID)
	is.Equal(*found.Frequency, "daily")
	is.Equal(db.queries, []string{`INSERT INTO "crons" ("job", "frequency") VALUES ($1, $2) ON CONFLICT ("job") DO UPDATE SET "job" = excluded."job" RETURNING "id", "job", "frequency"`})
	// an empty update is the same
	found, err = pogo.Crons.UpsertWithByJob(ctx, db, pogo.Crons.New().Job("standup").Frequency("weekly"), pogo.Crons.New())
	is.NoErr(err)
	is.Equal(*found.Frequency, "daily")
	// composite primary key
	variable, err := pogo.Variables.FindOrCreateByNameAndKey(ctx, db, pogo.Variables.New().Name("app").Key("port").Value("3000").Email("a@example.com").Count(1))
	is.NoErr(err)
	is.Equal(variable.Value, "3000")
	variable, err = pogo.Variables.FindOrCreateByNameAndKey(ctx, db, pogo.Variables.New().Name("app").Key("port").Value("4000").Email("b@example.com").Count(2))
	is.NoErr(err)
	is.Equal(variable.Value, "3000")
	is.Equal(variable.Count, 1)
}

func TestUpsertMany(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "crons")
	_, err := pogo.Crons.Create(ctx, db, pogo.Crons.New().Job("standup").Frequency("daily"))
	is.NoErr(err)
	db.queries = nil
	crons, err := pogo.Crons.UpsertManyByJob(ctx, db,
		pogo.Crons.New().Job("standup").Frequency("weekly"), // updates
		pogo.Crons.New().Job("report"),                      // creates, with different columns
		pogo.Crons.New().Job("report").Frequency("monthly"), // the same key again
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
		`INSERT INTO "crons" ("job", "frequency") VALUES ($1, $2) ON CONFLICT ("job") DO UPDATE SET "job" = excluded."job", "frequency" = excluded."frequency" RETURNING "id", "job", "frequency"`,
		`INSERT INTO "crons" ("job") VALUES ($1) ON CONFLICT ("job") DO UPDATE SET "job" = excluded."job" RETURNING "id", "job", "frequency"`,
		`INSERT INTO "crons" ("job", "frequency") VALUES ($1, $2) ON CONFLICT ("job") DO UPDATE SET "job" = excluded."job", "frequency" = excluded."frequency" RETURNING "id", "job", "frequency"`,
	})
	// nothing to upsert
	db.queries, db.batches = nil, 0
	crons, err = pogo.Crons.UpsertManyByJob(ctx, db)
	is.NoErr(err)
	is.Equal(crons, []*pogo.Cron{})
	is.Equal(db.batches, 0)
}

func TestUpsertManyAtomic(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "crons")
	// the second input reuses the first input's id, which isn't the conflict key
	_, err := pogo.Crons.UpsertManyByJob(ctx, db, pogo.Crons.New().Job("standup"), pogo.Crons.New().Job("report").ID(1))
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	is.True(ok)
	is.Equal(pgErr.Code, "23505") // unique_violation
	// the first upsert was rolled back too
	crons, err := pogo.Crons.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(crons), 0)
	// inputs must set the key, which is checked before sending anything
	db.queries, db.batches = nil, 0
	_, err = pogo.Crons.UpsertManyByJob(ctx, db, pogo.Crons.New().Job("standup"), pogo.Crons.New().Frequency("daily"))
	is.Equal(err.Error(), `pogo: unable to upsert cron: input 2: missing "job"`)
	is.Equal(db.batches, 0)
}

func TestUpsertManyTransaction(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "variables")
	tx, err := db.Begin(ctx)
	is.NoErr(err)
	variables, err := pogo.Variables.UpsertManyByNameAndKey(ctx, tx,
		pogo.Variables.New().Name("app").Key("port").Value("3000").Email("a@example.com").Count(1),
		pogo.Variables.New().Name("app").Key("host").Value("localhost").Email("b@example.com").Count(1),
	)
	is.NoErr(err)
	is.Equal(len(variables), 2)
	// visible inside the transaction, gone after rolling back
	variables, err = pogo.Variables.FindMany(ctx, tx)
	is.NoErr(err)
	is.Equal(len(variables), 2)
	is.NoErr(tx.Rollback(ctx))
	variables, err = pogo.Variables.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(variables), 0)
}

// types without a Go type are written and read as text
func TestFallbackTypes(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "measurements")
	measurement, err := pogo.Measurements.Create(ctx, db, pogo.Measurements.New().
		Ratio(0.5).
		Duration("1 day").
		Location("(1,2)").
		Pair("(1,hi)"),
	)
	is.NoErr(err)
	is.Equal(measurement.Ratio, float32(0.5))
	is.Equal(*measurement.Duration, "1 day")
	is.Equal(*measurement.Location, "(1,2)")
	is.Equal(*measurement.Pair, "(1,hi)")
	is.Equal(db.queries, []string{`INSERT INTO "measurements" ("ratio", "duration", "location", "pair") VALUES ($1, $2, $3, $4) RETURNING "id", "ratio", "duration"::text, "location"::text, "pair"::text`})
	measurement, err = pogo.Measurements.FindByID(ctx, db, measurement.ID)
	is.NoErr(err)
	is.Equal(*measurement.Location, "(1,2)")
	// no filters or sorts, since the database may not support them
	_, ok := reflect.TypeOf(pogo.Measurements.Where()).MethodByName("Location")
	is.True(!ok)
	_, ok = reflect.TypeOf(pogo.Measurements.Order()).MethodByName("LocationAsc")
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
	convo, err := pogo.Convos.Create(ctx, db, pogo.Convos.New().User("alice").State(state{Step: 1}))
	is.NoErr(err)
	is.Equal(string(convo.State), `{"step": 1}`)
	convo, err = pogo.Convos.Find(ctx, db, pogo.Convos.Where().State(map[string]int{"step": 1}))
	is.NoErr(err)
	is.Equal(convo.User, "alice")
	// raw JSON still works
	convo, err = pogo.Convos.UpdateByUser(ctx, db, "alice", pogo.Convos.New().State(json.RawMessage(`{"step":2}`)))
	is.NoErr(err)
	is.Equal(string(convo.State), `{"step": 2}`)
}

func TestEnumArrays(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "report_histories")
	history, err := pogo.ReportHistories.Create(ctx, db, pogo.ReportHistories.New().
		Statuses([]pogo.ReportStatus{pogo.ReportStatusAsked, pogo.ReportStatusSkip}).
		NullablePrevious(nil),
	)
	is.NoErr(err)
	is.Equal(history.Statuses, []pogo.ReportStatus{pogo.ReportStatusAsked, pogo.ReportStatusSkip})
	is.Equal(history.Previous, nil)
	is.Equal(db.queries, []string{`INSERT INTO "report_histories" ("statuses", "previous") VALUES ($1::text[]::"report_status"[], $2::text[]::"report_status"[]) RETURNING "id", "statuses"::text[], "previous"::text[]`})
	// filters
	histories, err := pogo.ReportHistories.FindMany(ctx, db, pogo.ReportHistories.Where().StatusesAll([]pogo.ReportStatus{pogo.ReportStatusSkip}).NullablePrevious(nil))
	is.NoErr(err)
	is.Equal(len(histories), 1)
	histories, err = pogo.ReportHistories.FindMany(ctx, db, pogo.ReportHistories.Where().StatusesAny([]pogo.ReportStatus{pogo.ReportStatusComplete}))
	is.NoErr(err)
	is.Equal(len(histories), 0)
	// updates
	previous := []pogo.ReportStatus{pogo.ReportStatusComplete}
	history, err = pogo.ReportHistories.UpdateByID(ctx, db, history.ID, pogo.ReportHistories.New().NullablePrevious(&previous))
	is.NoErr(err)
	is.Equal(*history.Previous, previous)
	history, err = pogo.ReportHistories.Find(ctx, db, pogo.ReportHistories.Where().NullablePrevious(&previous))
	is.NoErr(err)
	is.Equal(len(history.Statuses), 2)
}

// mixed-case enums need their names quoted in casts
func TestMixedCaseEnum(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "tasks")
	task, err := pogo.Tasks.Create(ctx, db, pogo.Tasks.New().State(pogo.TaskStateDone).Color("red"))
	is.NoErr(err)
	is.Equal(task.State, pogo.TaskStateDone)
	is.Equal(*task.Color, "red")
	tasks, err := pogo.Tasks.FindMany(ctx, db, pogo.Tasks.Where().StateIn(pogo.TaskStateDone, pogo.TaskStateTodo))
	is.NoErr(err)
	is.Equal(len(tasks), 1)
}
