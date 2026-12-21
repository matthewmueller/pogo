package sqlite_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/matryer/is"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/account"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/agent"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/card"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/cardlabel"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/convo"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/cron"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/document"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/exercise"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/framegoto"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/host"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/input"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/label"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/lane"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/measurement"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/member"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/memberproject"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/migrate"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/org"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/profile"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/project"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/report"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/session"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/standup"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/team"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/teammate"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/variable"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// testDB is a connection to a test database that records its queries
type testDB struct {
	*sql.DB
	queries []string
	before  func(sql string) // runs before each query, when set
}

func (db *testDB) record(query string) {
	db.queries = append(db.queries, query)
	if db.before != nil {
		db.before(query)
	}
}

// connector opens connections that record their queries in the test database
type connector struct {
	dsn string
	db  *testDB
}

var _ driver.Connector = (*connector)(nil)

func (c *connector) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.Driver().Open(c.dsn)
	if err != nil {
		return nil, err
	}
	return &recordConn{conn, c.db}, nil
}

func (c *connector) Driver() driver.Driver {
	return &sqlite.Driver{}
}

// conn is the driver's connection, which runs queries and transactions with
// a context
type conn interface {
	driver.Conn
	driver.QueryerContext
	driver.ExecerContext
	driver.ConnBeginTx
}

// recordConn records the queries and transactions of a connection
type recordConn struct {
	driver.Conn
	db *testDB
}

func (c *recordConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.db.record(query)
	return c.Conn.(conn).QueryContext(ctx, query, args)
}

func (c *recordConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.db.record(query)
	return c.Conn.(conn).ExecContext(ctx, query, args)
}

func (c *recordConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	c.db.record("BEGIN")
	tx, err := c.Conn.(conn).BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &recordTx{tx, c.db}, nil
}

// recordTx records the end of a transaction
type recordTx struct {
	driver.Tx
	db *testDB
}

func (tx *recordTx) Commit() error {
	tx.db.record("COMMIT")
	return tx.Tx.Commit()
}

func (tx *recordTx) Rollback() error {
	tx.db.record("ROLLBACK")
	return tx.Tx.Rollback()
}

// createDB creates a database with the test schema in a temporary directory
// and returns its path
func createDB(t testing.TB) string {
	t.Helper()
	is := is.New(t)
	schema, err := os.ReadFile(filepath.Join("..", "..", "..", "sqlite", "testdata", "schema.sql"))
	is.NoErr(err)
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := sql.Open("sqlite", path)
	is.NoErr(err)
	defer db.Close()
	_, err = db.ExecContext(t.Context(), string(schema))
	is.NoErr(err)
	return path
}

// connect to a new test database. It's in WAL mode, so a transaction that
// reads keeps its snapshot while another connection writes.
func connect(t testing.TB) *testDB {
	t.Helper()
	db := &testDB{}
	db.DB = sql.OpenDB(&connector{createDB(t) + dsn, db})
	t.Cleanup(func() { db.Close() })
	return db
}

// dsn is the query of the test databases' DSNs
const dsn = "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"

// code of the SQLite error, or 0 if it isn't one
func code(err error) int {
	if sqliteErr, ok := errors.AsType[*sqlite.Error](err); ok {
		return sqliteErr.Code()
	}
	return 0
}

// a trigger that skips the row returns an error instead of a missing row
func TestCreateSkipped(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	_, err := db.ExecContext(ctx, `CREATE TRIGGER "skip" BEFORE INSERT ON "orgs" WHEN NEW."name" = 'skip' BEGIN SELECT RAISE(IGNORE); END`)
	is.NoErr(err)
	_, err = org.Create(ctx, db, org.New().Name("skip"))
	is.True(pogo.IsNotFound(err))
	_, err = org.UpsertByID(ctx, db, org.New().ID(1).Name("skip"))
	is.True(pogo.IsNotFound(err))
	_, err = org.UpsertManyByID(ctx, db, org.New().ID(1).Name("acme"), org.New().ID(2).Name("skip"))
	is.True(errors.Is(err, sql.ErrNoRows))
	// the batch is rolled back
	orgs, err := org.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(orgs), 0)
}

func TestCreate(t *testing.T) {
	is := is.New(t)
	db := connect(t)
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
	is.Equal(string(row.Scope), `["chat","bot"]`)
	is.Equal(*row.Email, "jack@example.com")
	is.Equal(row.StripeID, nil)
	// defaults
	is.Equal(row.Active, true)
	is.Equal(row.FreeTeammates, 4)
	is.Equal(row.CostPerUser, 1)
	is.Equal(db.queries, []string{`INSERT INTO "teams" ("token", "team_name", "scope", "email", "stripe_id") VALUES (?1, ?2, ?3, ?4, ?5) RETURNING "id", "token", "team_name", CAST("scope" AS BLOB), "email", "stripe_id", "active", "free_teammates", "cost_per_user"`})
}

func TestCreateDefaultValues(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	frameGoto, err := framegoto.Create(t.Context(), db, framegoto.New())
	is.NoErr(err)
	is.Equal(frameGoto.ID, 1)
	is.Equal(db.queries, []string{`INSERT INTO "frame_gotos" ("id") VALUES (NULL) RETURNING "id"`})
	// the first column is a rowid, so NULL gives it the next one
	row, err := team.Create(t.Context(), db, team.New().Token(1).TeamName("jack"))
	is.NoErr(err)
	is.Equal(row.ID, 1)
}

func TestCreateUniqueViolation(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	_, err := team.Create(t.Context(), db, team.New().Token(10).TeamName("jack"))
	is.NoErr(err)
	_, err = team.Create(t.Context(), db, team.New().Token(10).TeamName("jill"))
	is.Equal(code(err), sqlite3.SQLITE_CONSTRAINT_UNIQUE)
}

func TestCreateMany(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	crons, err := cron.CreateMany(t.Context(), db,
		cron.New().Job("standup").Frequency("daily"),
		cron.New().Job("report"),
	)
	is.NoErr(err)
	// SQLite doesn't have DEFAULT in VALUES, so the default is NULL
	is.Equal(db.queries, []string{`INSERT INTO "crons" ("job", "frequency") VALUES (?1, ?2), (?3, NULL) RETURNING "id", "job", "frequency"`})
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
	db := connect(t)
	teams, err := team.CreateMany(t.Context(), db,
		team.New().Token(1).TeamName("jack").Active(false),
		team.New().Token(2).TeamName("jill"),
	)
	is.NoErr(err)
	is.Equal(db.queries, []string{`INSERT INTO "teams" ("token", "team_name", "active") VALUES (?1, ?2, ?3), (?4, ?5, (true)) RETURNING "id", "token", "team_name", CAST("scope" AS BLOB), "email", "stripe_id", "active", "free_teammates", "cost_per_user"`})
	is.Equal(len(teams), 2)
	is.Equal(teams[0].Active, false)
	is.Equal(teams[1].Active, true) // the default, not NULL
	// defaults that are expressions
	hosts, err := host.CreateMany(t.Context(), db,
		host.New().Name("a.com").CreatedAt(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)),
		host.New().Name("b.com"),
	)
	is.NoErr(err)
	is.Equal(hosts[0].CreatedAt.Year(), 2026)
	is.True(time.Since(hosts[1].CreatedAt) < time.Hour)
}

func TestCreateManyDefaultValues(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	frameGotos, err := framegoto.CreateMany(t.Context(), db, framegoto.New(), framegoto.New())
	is.NoErr(err)
	is.Equal(db.queries, []string{`INSERT INTO "frame_gotos" ("id") VALUES (NULL), (NULL) RETURNING "id"`})
	is.Equal(len(frameGotos), 2)
	is.Equal(frameGotos[0].ID, 1)
	is.Equal(frameGotos[1].ID, 2)
}

// inputs of any table can be created together, e.g. to seed a database
func TestCreatable(t *testing.T) {
	is := is.New(t)
	db := connect(t)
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

// check constraints work like enums
func TestCreateCheck(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	teamRow, err := team.Create(t.Context(), db, team.New().Token(10).TeamName("jack"))
	is.NoErr(err)
	teammateRow, err := teammate.Create(t.Context(), db, teammate.New().TeamID(teamRow.ID).SlackID("U1").Username("alice").Timezone("UTC"))
	is.NoErr(err)
	standupRow, err := standup.Create(t.Context(), db, standup.New().TeamID(teamRow.ID).Name("daily").Channel("C1").Time("09:00").Timezone("UTC"))
	is.NoErr(err)
	reportRow, err := report.Create(t.Context(), db, report.New().TeammateID(teammateRow.ID).StandupID(standupRow.ID).Status("COMPLETE"))
	is.NoErr(err)
	is.Equal(reportRow.Status, "COMPLETE")
	is.Equal(reportRow.PostID, nil)
	// defaults to ASKED
	reportRow, err = report.Create(t.Context(), db, report.New().TeammateID(teammateRow.ID).StandupID(standupRow.ID))
	is.NoErr(err)
	is.Equal(reportRow.Status, "ASKED")
	_, err = report.Create(t.Context(), db, report.New().TeammateID(teammateRow.ID).StandupID(standupRow.ID).Status("LOST"))
	is.Equal(code(err), sqlite3.SQLITE_CONSTRAINT_CHECK)
}

func TestCreateTypes(t *testing.T) {
	is := is.New(t)
	db := connect(t)

	// json
	convoRow, err := convo.Create(t.Context(), db, convo.New().
		User("alice").
		State(json.RawMessage(`{"step": 1}`)).
		TTL(60),
	)
	is.NoErr(err)
	is.Equal(string(convoRow.State), `{"step":1}`)
	is.Equal(*convoRow.TTL, 60)

	// decimal
	exerciseRow, err := exercise.Create(t.Context(), db, exercise.New().Distance(1.5))
	is.NoErr(err)
	is.Equal(exerciseRow.Distance, 1.5)

	// datetime
	crawledAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	hostRow, err := host.Create(t.Context(), db, host.New().
		Name("example.com").
		CrawledAt(crawledAt),
	)
	is.NoErr(err)
	is.Equal(hostRow.ID, 1)
	is.True(hostRow.CrawledAt.Equal(crawledAt))
	is.True(!hostRow.CreatedAt.IsZero())

	// blob and bigint
	sessionRow, err := session.Create(t.Context(), db, session.New().
		ID("abc").
		Data([]byte("hello")).
		Expiry(42),
	)
	is.NoErr(err)
	is.Equal(sessionRow.Data, []byte("hello"))
	is.Equal(sessionRow.Expiry, int64(42))

	// a NULL json column
	accountRow, err := account.Create(t.Context(), db, account.New().
		Email("a@example.com").
		Handle("a").
		UUID("6ba7b810-9dad-11d1-80b4-00c04fd430c8").
		Balance(2.5).
		Avatar([]byte{0xff}).
		Nickname("ann"),
	)
	is.NoErr(err)
	is.Equal(*accountRow.UUID, "6ba7b810-9dad-11d1-80b4-00c04fd430c8")
	is.Equal(*accountRow.Balance, 2.5)
	is.Equal(*accountRow.Avatar, []byte{0xff})
	is.Equal(*accountRow.Nickname, "ann")
	is.Equal(accountRow.DeletedAt, nil)
}

// generated columns are read like other columns
func TestCreateGenerated(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	row, err := document.Create(t.Context(), db, document.New().Title("Hello World"))
	is.NoErr(err)
	is.Equal(row.ID, 1)
	is.Equal(*row.Slug, "hello-world")
}

func TestCreateCollisions(t *testing.T) {
	is := is.New(t)
	db := connect(t)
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

// the columns of the teams table to select
const teamColumns = `"id", "token", "team_name", CAST("scope" AS BLOB), "email", "stripe_id", "active", "free_teammates", "cost_per_user"`

func TestFind(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	createTeams(t, db)
	row, err := team.Find(t.Context(), db, team.Where().TeamName("jill"))
	is.NoErr(err)
	is.Equal(row.Token, 2)
	is.Equal(db.queries, []string{`SELECT ` + teamColumns + ` FROM "teams" WHERE "team_name" = ?1 LIMIT ?2`})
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
	db := connect(t)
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
	// unique index
	_, err = account.Create(t.Context(), db, account.New().Email("a@example.com").Handle("a"))
	is.NoErr(err)
	accountRow, err := account.FindByEmail(t.Context(), db, "a@example.com")
	is.NoErr(err)
	is.Equal(accountRow.Handle, "a")
	// a partial unique index isn't a key
	code, err := os.ReadFile(filepath.Join("internal", "pogo", "account", "account.go"))
	is.NoErr(err)
	is.True(!strings.Contains(string(code), "func FindByHandle("))
}

func TestFindMany(t *testing.T) {
	is := is.New(t)
	db := connect(t)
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
	is.Equal(db.queries, []string{`SELECT ` + teamColumns + ` FROM "teams" WHERE "team_name" LIKE ?1 ESCAPE '\' AND "token" > ?2 ORDER BY "team_name" DESC`})
	// no matches
	teams, err = team.FindMany(t.Context(), db, team.Where().TeamName("jim"))
	is.NoErr(err)
	is.Equal(teams, []*pogo.Team{})
}

func TestWhere(t *testing.T) {
	is := is.New(t)
	db := connect(t)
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
	// LIKE ignores the case of ASCII letters
	is.Equal(find(team.Where().TeamNameContains("I")), []string{"jill"})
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
	// COLLATE NOCASE compares case insensitively
	is.Equal(find(team.Where().Email("JILL@example.com")), []string{"jill"})
	// each value of an In is a param
	db.queries = nil
	is.Equal(find(team.Where().TokenIn(1, 3).TeamNameNotIn("jack")), []string{"john"})
	is.Equal(db.queries, []string{`SELECT ` + teamColumns + ` FROM "teams" WHERE "token" IN (?1, ?2) AND "team_name" NOT IN (?3) ORDER BY "token" ASC`})
	// JSON isn't filtered
	_, ok := reflect.TypeOf(team.Where()).MethodByName("Scope")
	is.True(!ok)
}

// LIKE's wildcards and escape character in a value match literally
func TestWhereLike(t *testing.T) {
	is := is.New(t)
	db := connect(t)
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
	db := connect(t)
	createTeams(t, db)
	find := func(filter *team.Filter) []string {
		t.Helper()
		teams, err := team.FindMany(t.Context(), db, filter, team.OrderBy().TokenAsc())
		is.NoErr(err)
		return names(teams)
	}
	// each filter's chain is combined with AND, and the Or with the rest of the
	// chain. Each value of an In is a param, numbered in order.
	db.queries = nil
	is.Equal(find(team.Where().TokenLt(3).Or(team.Where().TeamName("jack"), team.Where().Active(false).TokenIn(2, 3)).TeamNameNot("john")), []string{"jack", "jill"})
	is.Equal(db.queries, []string{`SELECT ` + teamColumns + ` FROM "teams" WHERE "token" < ?1 AND (("team_name" = ?2) OR ("active" = ?3 AND "token" IN (?4, ?5))) AND "team_name" != ?6 ORDER BY "token" ASC`})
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
	db := connect(t)
	// datetimes
	crawledAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	_, err := host.Create(t.Context(), db, host.New().Name("example.com").CrawledAt(crawledAt))
	is.NoErr(err)
	_, err = host.Find(t.Context(), db, host.Where().CrawledAtGt(crawledAt.Add(-time.Hour)))
	is.NoErr(err)
	_, err = host.Find(t.Context(), db, host.Where().CrawledAtGt(crawledAt))
	is.True(pogo.IsNotFound(err))
	_, err = host.Find(t.Context(), db, host.Where().CrawledAt(crawledAt))
	is.NoErr(err)
	// blobs
	_, err = session.Create(t.Context(), db, session.New().ID("abc").Data([]byte("hello")).Expiry(42))
	is.NoErr(err)
	row, err := session.Find(t.Context(), db, session.Where().Data([]byte("hello")))
	is.NoErr(err)
	is.Equal(row.ID, "abc")
	// decimals
	_, err = exercise.CreateMany(t.Context(), db, exercise.New().Distance(1.5), exercise.New().Distance(2.25))
	is.NoErr(err)
	exercises, err := exercise.FindMany(t.Context(), db, exercise.Where().DistanceGt(2))
	is.NoErr(err)
	is.Equal(len(exercises), 1)
	is.Equal(exercises[0].Distance, 2.25)
}

func TestUpdate(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	createTeams(t, db)
	teams, err := team.UpdateMany(t.Context(), db, team.New().TeamName("jane").NullableEmail(nil), team.Where().TeamName("jill"))
	is.NoErr(err)
	is.Equal(len(teams), 1)
	is.Equal(teams[0].TeamName, "jane")
	is.Equal(teams[0].Email, nil)
	is.Equal(teams[0].Token, 2)
	// set params come before the where params
	is.Equal(db.queries, []string{`UPDATE "teams" SET "team_name" = ?1, "email" = ?2 WHERE "team_name" = ?3 RETURNING ` + teamColumns})
	// nothing to update sets a column to itself, so the rows are still locked
	db.queries = nil
	teams, err = team.UpdateMany(t.Context(), db, team.New(), team.Where().TeamName("jane")) //pogo:ignore testing an input without columns
	is.NoErr(err)
	is.Equal(len(teams), 1)
	is.Equal(teams[0].TeamName, "jane")
	is.Equal(db.queries, []string{`UPDATE "teams" SET "id" = "id" WHERE "team_name" = ?1 RETURNING ` + teamColumns})
	// and a row that doesn't exist isn't found
	_, err = team.UpdateByID(t.Context(), db, 404, team.New()) //pogo:ignore testing an input without columns
	is.True(pogo.IsNotFound(err))
}

func TestUpdateBy(t *testing.T) {
	is := is.New(t)
	db := connect(t)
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
	db := connect(t)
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
	db := connect(t)
	teams := createTeams(t, db)
	row, err := team.DeleteByToken(t.Context(), db, 1)
	is.NoErr(err)
	is.Equal(row.TeamName, "jack")
	is.Equal(db.queries, []string{`DELETE FROM "teams" WHERE "token" = ?1 RETURNING ` + teamColumns})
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
	db := connect(t)
	createTeams(t, db)
	teams, err := team.DeleteMany(t.Context(), db, team.Where().TokenGte(2))
	is.NoErr(err)
	is.Equal(len(teams), 2)
	is.Equal(db.queries, []string{`DELETE FROM "teams" WHERE "token" >= ?1 RETURNING ` + teamColumns})
	remaining, err := team.FindMany(t.Context(), db)
	is.NoErr(err)
	is.Equal(names(remaining), []string{"jack"})
}

func TestUpsert(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	// creates
	row, err := cron.UpsertByJob(t.Context(), db, cron.New().Job("standup").Frequency("daily"))
	is.NoErr(err)
	is.Equal(row.Job, "standup")
	is.Equal(db.queries, []string{`INSERT INTO "crons" ("job", "frequency") VALUES (?1, ?2) ON CONFLICT ("job") DO UPDATE SET "job" = excluded."job", "frequency" = excluded."frequency" RETURNING "id", "job", "frequency"`})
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
	// rowids can be upserted by, since new rowids are always after the largest
	row, err = cron.UpsertByID(t.Context(), db, cron.New().ID(10).Job("report"))
	is.NoErr(err)
	is.Equal(row.ID, 10)
	row, err = cron.Create(t.Context(), db, cron.New().Job("cleanup"))
	is.NoErr(err)
	is.Equal(row.ID, 11)
}

func TestUpsertBy(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	// composite primary key
	_, err := variable.UpsertByNameAndKey(t.Context(), db, variable.New().Name("app").Key("port").Value("3000").Email("a@example.com").Count(1))
	is.NoErr(err)
	variableRow, err := variable.UpsertByNameAndKey(t.Context(), db, variable.New().Name("app").Key("port").Value("4000").Email("a@example.com").Count(2))
	is.NoErr(err)
	is.Equal(variableRow.Value, "4000")
	is.Equal(variableRow.Count, 2)
	// every column of the key must be set
	_, err = variable.UpsertByNameAndKey(t.Context(), db, variable.New().Name("app").Value("4000").Email("a@example.com").Count(2)) //pogo:ignore testing the error
	is.Equal(err.Error(), `pogo: unable to upsert variable: missing "key"`)
	// unique constraint
	variableRow, err = variable.UpsertByValueAndEmail(t.Context(), db, variable.New().Value("4000").Email("a@example.com").Name("app").Key("port").Count(3))
	is.NoErr(err)
	is.Equal(variableRow.Count, 3)
	// unique index
	_, err = account.UpsertByEmail(t.Context(), db, account.New().Email("a@example.com").Handle("a"))
	is.NoErr(err)
	accountRow, err := account.UpsertByEmail(t.Context(), db, account.New().Email("a@example.com").Handle("b"))
	is.NoErr(err)
	is.Equal(accountRow.ID, 1)
	is.Equal(accountRow.Handle, "b")
}

func TestLimit(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	createTeams(t, db)
	order := team.OrderBy().TokenAsc()
	teams, err := team.FindMany(t.Context(), db, team.Where().TokenGt(0), order, team.Limit(2), team.Offset(1))
	is.NoErr(err)
	is.Equal(names(teams), []string{"jill", "john"})
	is.Equal(db.queries, []string{`SELECT ` + teamColumns + ` FROM "teams" WHERE "token" > ?1 ORDER BY "token" ASC LIMIT ?2 OFFSET ?3`})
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
	is.Equal(db.queries, []string{`SELECT ` + teamColumns + ` FROM "teams" ORDER BY "token" ASC LIMIT ?1`})
	// find always limits to 1, but uses the offset
	teamRow, err := team.Find(t.Context(), db, order, team.Limit(10), team.Offset(1))
	is.NoErr(err)
	is.Equal(teamRow.TeamName, "jill")
	// SQLite needs a LIMIT with an OFFSET, where -1 is no limit
	db.queries = nil
	teams, err = team.FindMany(t.Context(), db, order, team.Offset(1))
	is.NoErr(err)
	is.Equal(names(teams), []string{"jill", "john"})
	is.Equal(db.queries, []string{`SELECT ` + teamColumns + ` FROM "teams" ORDER BY "token" ASC LIMIT ?1 OFFSET ?2`})
}

// updates and deletes need a filter with a condition, and UpdateAll and
// DeleteAll change every row
func TestUpdateDeleteAll(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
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
	is.Equal(db.queries[0], `UPDATE "teams" SET "cost_per_user" = ?1 RETURNING `+teamColumns)
	teams, err = team.DeleteAll(ctx, db)
	is.NoErr(err)
	is.Equal(len(teams), 3)
	is.Equal(db.queries[1], `DELETE FROM "teams" RETURNING `+teamColumns)
}

func TestExecUpdateDelete(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	createTeams(t, db)
	_, err := team.ExecUpdateMany(ctx, db, team.New().CostPerUser(5), team.Where()) //pogo:ignore testing the error
	is.Equal(err.Error(), "pogo: unable to update team: no filter, use ExecUpdateAll to update every row")
	_, err = team.ExecDeleteMany(ctx, db, nil) //pogo:ignore testing the error
	is.Equal(err.Error(), "pogo: unable to delete team: no filter, use ExecDeleteAll to delete every row")
	is.Equal(len(db.queries), 0)

	n, err := team.ExecUpdateMany(ctx, db, team.New().CostPerUser(5), team.Where().TokenGt(1))
	is.NoErr(err)
	is.Equal(n, int64(2))
	is.Equal(db.queries, []string{`UPDATE "teams" SET "cost_per_user" = ?1 WHERE "token" > ?2`})

	db.queries = nil
	n, err = team.ExecUpdateAll(ctx, db, team.New().CostPerUser(7))
	is.NoErr(err)
	is.Equal(n, int64(3))
	is.Equal(db.queries, []string{`UPDATE "teams" SET "cost_per_user" = ?1`})

	db.queries = nil
	n, err = team.ExecDeleteMany(ctx, db, team.Where().TokenGt(1))
	is.NoErr(err)
	is.Equal(n, int64(2))
	is.Equal(db.queries, []string{`DELETE FROM "teams" WHERE "token" > ?1`})

	db.queries = nil
	n, err = team.ExecDeleteAll(ctx, db)
	is.NoErr(err)
	is.Equal(n, int64(1))
	is.Equal(db.queries, []string{`DELETE FROM "teams"`})
}

func TestBoundedUpdateDelete(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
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
	is.Equal(db.queries, []string{`UPDATE "teams" SET "cost_per_user" = ?1 WHERE "id" IN (SELECT "id" FROM "teams" WHERE "token" > ?2 ORDER BY "token" ASC LIMIT ?3)`})
	updated, err := team.FindMany(ctx, db, team.Where().CostPerUser(9), team.OrderBy().TokenAsc())
	is.NoErr(err)
	is.Equal(names(updated), []string{"jack", "jill"})

	// bounded UpdateMany returns only the updated rows
	db.queries = nil
	rows, err := team.UpdateMany(ctx, db,
		team.New().CostPerUser(11),
		team.Where().TokenGt(0),
		team.OrderBy().TokenDesc(),
		team.Limit(1),
	)
	is.NoErr(err)
	is.Equal(names(rows), []string{"john"})
	is.Equal(db.queries, []string{`UPDATE "teams" SET "cost_per_user" = ?1 WHERE "id" IN (SELECT "id" FROM "teams" WHERE "token" > ?2 ORDER BY "token" DESC LIMIT ?3) RETURNING ` + teamColumns})

	// bounded ExecDeleteMany deletes only the first 2 by token
	db.queries = nil
	n, err = team.ExecDeleteMany(ctx, db,
		team.Where().TokenGt(0),
		team.OrderBy().TokenAsc(),
		team.Limit(2),
	)
	is.NoErr(err)
	is.Equal(n, int64(2))
	is.Equal(db.queries, []string{`DELETE FROM "teams" WHERE "id" IN (SELECT "id" FROM "teams" WHERE "token" > ?1 ORDER BY "token" ASC LIMIT ?2)`})
	left, err := team.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(names(left), []string{"john"})

	// bounded DeleteMany returns the deleted row
	db.queries = nil
	rows, err = team.DeleteMany(ctx, db, team.Where().TokenGt(0), team.OrderBy().TokenAsc(), team.Limit(1))
	is.NoErr(err)
	is.Equal(names(rows), []string{"john"})
	is.Equal(db.queries, []string{`DELETE FROM "teams" WHERE "id" IN (SELECT "id" FROM "teams" WHERE "token" > ?1 ORDER BY "token" ASC LIMIT ?2) RETURNING ` + teamColumns})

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
	is.Equal(db.queries, []string{`DELETE FROM "variables" WHERE ("name", "key") IN (SELECT "name", "key" FROM "variables" WHERE "name" = ?1 ORDER BY "count" ASC LIMIT ?2)`})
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
	_, err = migrate.ExecDeleteMany(ctx, db, migrate.Where().Version(1), migrate.OrderBy().VersionAsc(), migrate.Limit(1))
	is.Equal(err.Error(), "pogo: unable to delete migrate: a limit or lock needs a primary key")
}

// conditions and includes from another table don't compile, and neither do
// conditions other than filters in updates and deletes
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
	db := connect(t)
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
	db := connect(t)
	createTeams(t, db)
	teams, err := team.FindMany(t.Context(), db, team.OrderBy().ActiveAsc().TokenDesc())
	is.NoErr(err)
	is.Equal(names(teams), []string{"jill", "john", "jack"})
	is.Equal(db.queries, []string{`SELECT ` + teamColumns + ` FROM "teams" ORDER BY "active" ASC, "token" DESC`})
	teams, err = team.FindMany(t.Context(), db, team.OrderBy().ActiveDesc().TeamNameAsc())
	is.NoErr(err)
	is.Equal(names(teams), []string{"jack", "john", "jill"})
}

// SQLite sorts NULLs first with ASC and last with DESC
func TestOrderNulls(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	createTeams(t, db)
	// only jill has an email
	teams, err := team.FindMany(t.Context(), db, team.OrderBy().EmailAsc().TokenAsc())
	is.NoErr(err)
	is.Equal(names(teams), []string{"jack", "john", "jill"})
	teams, err = team.FindMany(t.Context(), db, team.OrderBy().EmailAscNullsLast().TokenAsc())
	is.NoErr(err)
	is.Equal(names(teams), []string{"jill", "jack", "john"})
	is.Equal(db.queries[1], `SELECT `+teamColumns+` FROM "teams" ORDER BY "email" ASC NULLS LAST, "token" ASC`)
	teams, err = team.FindMany(t.Context(), db, team.OrderBy().EmailDescNullsFirst().TokenAsc())
	is.NoErr(err)
	is.Equal(names(teams), []string{"jack", "john", "jill"})
}

func TestUpsertWith(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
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
	is.Equal(db.queries, []string{`INSERT INTO "hosts" ("name", "created_at", "updated_at") VALUES (?1, ?2, ?3) ON CONFLICT ("name") DO UPDATE SET "updated_at" = ?4 RETURNING "id", "name", "created_at", "updated_at", "crawl_key", "crawled_at"`})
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
	db := connect(t)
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
	is.Equal(db.queries, []string{`INSERT INTO "crons" ("job", "frequency") VALUES (?1, ?2) ON CONFLICT ("job") DO UPDATE SET "job" = excluded."job" RETURNING "id", "job", "frequency"`})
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
	db := connect(t)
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
	// one transaction, where each input only updates its own columns
	is.Equal(db.queries, []string{
		`BEGIN`,
		`INSERT INTO "crons" ("job", "frequency") VALUES (?1, ?2) ON CONFLICT ("job") DO UPDATE SET "job" = excluded."job", "frequency" = excluded."frequency" RETURNING "id", "job", "frequency"`,
		`INSERT INTO "crons" ("job") VALUES (?1) ON CONFLICT ("job") DO UPDATE SET "job" = excluded."job" RETURNING "id", "job", "frequency"`,
		`INSERT INTO "crons" ("job", "frequency") VALUES (?1, ?2) ON CONFLICT ("job") DO UPDATE SET "job" = excluded."job", "frequency" = excluded."frequency" RETURNING "id", "job", "frequency"`,
		`COMMIT`,
	})
	// nothing to upsert
	db.queries = nil
	crons, err = cron.UpsertManyByJob(ctx, db)
	is.NoErr(err)
	is.Equal(crons, []*pogo.Cron{})
	is.Equal(len(db.queries), 0)
}

func TestUpsertManyAtomic(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	// the second input reuses the first input's id, which isn't the conflict key
	_, err := cron.UpsertManyByJob(ctx, db, cron.New().Job("standup"), cron.New().Job("report").ID(1))
	is.Equal(code(err), sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY)
	// the first upsert was rolled back too
	crons, err := cron.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(crons), 0)
	// inputs must set the key, which is checked before running anything
	db.queries = nil
	_, err = cron.UpsertManyByJob(ctx, db, cron.New().Job("standup"), cron.New().Frequency("daily")) //pogo:ignore testing the error
	is.Equal(err.Error(), `pogo: unable to upsert cron: input 2: missing "job"`)
	is.Equal(len(db.queries), 0)
}

func TestUpsertManyTransaction(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	tx, err := db.BeginTx(ctx, nil)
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
	is.NoErr(tx.Rollback())
	variables, err = variable.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(variables), 0)
	// the caller's transaction is used as is
	is.Equal(strings.Count(strings.Join(db.queries, "\n"), "BEGIN"), 1)
}

// times are written in SQLite's format, whatever format the driver writes
// times in, so they compare with CURRENT_TIMESTAMP and work with SQLite's date
// functions
func TestTimeFormat(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	// timestamps are written in UTC
	tokyo := time.FixedZone("JST", 9*60*60)
	crawledAt := time.Date(2026, 1, 2, 12, 4, 5, 500_000_000, tokyo)
	hostRow, err := host.Create(ctx, db, host.New().Name("example.com").CrawledAt(crawledAt))
	is.NoErr(err)
	is.True(hostRow.CrawledAt.Equal(crawledAt))
	var stored, day string
	is.NoErr(db.QueryRowContext(ctx, `SELECT "crawled_at" || '', date("crawled_at") FROM "hosts"`).Scan(&stored, &day))
	is.Equal(stored, "2026-01-02 03:04:05.5")
	is.Equal(day, "2026-01-02")
	// created_at defaults to CURRENT_TIMESTAMP, which compares with times
	hosts, err := host.FindMany(ctx, db, host.Where().CreatedAtGt(time.Now().Add(-time.Minute)).CreatedAtLt(time.Now().Add(time.Minute)))
	is.NoErr(err)
	is.Equal(len(hosts), 1)
	// nullable times, and the times of an In
	hosts, err = host.FindMany(ctx, db, host.Where().NullableCrawledAt(&crawledAt).CrawledAtIn(crawledAt.UTC()))
	is.NoErr(err)
	is.Equal(len(hosts), 1)
	// dates are written in their own time zone, so they stay on the same day
	bornOn := time.Date(2026, 1, 2, 0, 0, 0, 0, tokyo)
	accountRow, err := account.Create(ctx, db, account.New().Email("a@example.com").Handle("a").BornOn(bornOn))
	is.NoErr(err)
	is.Equal(accountRow.BornOn.Format(time.DateOnly), "2026-01-02")
	is.NoErr(db.QueryRowContext(ctx, `SELECT "born_on" || '' FROM "accounts"`).Scan(&stored))
	is.Equal(stored, "2026-01-02")
	_, err = account.Find(ctx, db, account.Where().BornOn(bornOn))
	is.NoErr(err)
	// nil is NULL
	accountRow, err = account.UpdateByEmail(ctx, db, "a@example.com", account.New().NullableBornOn(nil))
	is.NoErr(err)
	is.Equal(accountRow.BornOn, nil)
}

// types without a Go type are read as strings
func TestFallbackTypes(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	row, err := measurement.Create(ctx, db, measurement.New().
		Ratio(0.5).
		Location("(1,2)").
		Anything("hi"),
	)
	is.NoErr(err)
	is.Equal(row.Ratio, 0.5)
	is.Equal(*row.Location, "(1,2)")
	is.Equal(*row.Anything, "hi")
	// columns without a type hold values of any type
	_, err = db.ExecContext(ctx, `INSERT INTO "measurements" ("id", "ratio", "anything") VALUES (2, 1, 42)`)
	is.NoErr(err)
	row, err = measurement.FindByID(ctx, db, 2)
	is.NoErr(err)
	is.Equal(*row.Anything, "42")
	// no filters or sorts, since the values may have different types
	_, ok := reflect.TypeOf(measurement.Where()).MethodByName("Anything")
	is.True(!ok)
	_, ok = reflect.TypeOf(measurement.OrderBy()).MethodByName("AnythingAsc")
	is.True(!ok)
}

// JSON inputs take any value and marshal it
func TestJSONInput(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	type state struct {
		Step int `json:"step"`
	}
	row, err := convo.Create(ctx, db, convo.New().User("alice").State(state{Step: 1}))
	is.NoErr(err)
	is.Equal(string(row.State), `{"step":1}`)
	// raw JSON still works
	row, err = convo.UpdateByUser(ctx, db, "alice", convo.New().State(json.RawMessage(`{"step":2}`)))
	is.NoErr(err)
	is.Equal(string(row.State), `{"step":2}`)
	// it's stored as text, so SQLite's JSON functions work
	var step int
	is.NoErr(db.QueryRowContext(ctx, `SELECT "state" ->> '$.step' FROM "convos"`).Scan(&step))
	is.Equal(step, 2)
	// marshaling errors are returned
	_, err = convo.UpdateByUser(ctx, db, "alice", convo.New().State(func() {}))
	is.True(err != nil)
	is.True(strings.Contains(err.Error(), "unsupported type: func()"))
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
	db := connect(t)
	createOrgs(t, db)
	orgs, err := org.FindMany(t.Context(), db,
		org.OrderBy().IDAsc(),
		org.Include().Projects(project.OrderBy().SlugDesc()),
	)
	is.NoErr(err)
	// in a transaction, so the queries read the same snapshot
	is.Equal(db.queries, []string{
		`BEGIN`,
		`SELECT "id", "name" FROM "orgs" ORDER BY "id" ASC`,
		`SELECT "id", "org_id", "slug" FROM "projects" WHERE "org_id" IN (?1, ?2) ORDER BY "slug" DESC`,
		`ROLLBACK`,
	})
	is.Equal(pluck(orgs[0].Projects, func(p *pogo.Project) string { return p.Slug }), []string{"web", "api"})
	// included, but none
	is.Equal(orgs[1].Projects, []*pogo.Project{})
	// not included
	is.Equal(orgs[0].Members, nil) //pogo:ignore asserting it's nil
}

func TestIncludeBelongsTo(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	createOrgs(t, db)
	lanes, err := lane.FindMany(t.Context(), db, lane.OrderBy().IDAsc(), lane.Include().Manager().Project())
	is.NoErr(err)
	is.Equal(len(db.queries), 5)
	// keys are distinct, without NULLs
	is.Equal(db.queries[2], `SELECT "id", "org_id", "name" FROM "members" WHERE "id" IN (?1)`)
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
	db := connect(t)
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
	db := connect(t)
	createOrgs(t, db)
	cards, err := card.FindMany(ctx, db, card.OrderBy().IDAsc(), card.Include().Labels(label.OrderBy().NameDesc()))
	is.NoErr(err)
	is.Equal(db.queries, []string{
		`BEGIN`,
		`SELECT "id", "lane_id", "parent_id", "title" FROM "cards" ORDER BY "id" ASC`,
		`SELECT "card_id", "label_id" FROM "cards_labels" WHERE "card_id" IN (?1, ?2, ?3)`,
		`SELECT "id", "name" FROM "labels" WHERE "id" IN (?1, ?2) ORDER BY "name" DESC`,
		`ROLLBACK`,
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
	db := connect(t)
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
	db := connect(t)
	createOrgs(t, db)
	// the conditions filter what's included, not which rows are found
	orgs, err := org.FindMany(t.Context(), db, org.OrderBy().IDAsc(), org.Include().Projects(project.Where().Slug("web")))
	is.NoErr(err)
	is.Equal(db.queries[2], `SELECT "id", "org_id", "slug" FROM "projects" WHERE "org_id" IN (?1, ?2) AND "slug" = ?3`)
	is.Equal(len(orgs), 2)
	is.Equal(pluck(orgs[0].Projects, func(p *pogo.Project) string { return p.Slug }), []string{"web"})
}

func TestIncludeNoRows(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	createOrgs(t, db)
	orgs, err := org.FindMany(t.Context(), db, org.Where().Name("missing"), org.Include().Projects().Members())
	is.NoErr(err)
	is.Equal(len(orgs), 0)
	is.Equal(db.queries, []string{
		`BEGIN`,
		`SELECT "id", "name" FROM "orgs" WHERE "name" = ?1`,
		`ROLLBACK`,
	})
}

func TestIncludeFind(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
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
	db := connect(t)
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
	db := connect(t)
	createOrgs(t, db)
	// delete the project, and its lanes, after the lanes are found
	db.before = func(sql string) {
		if strings.HasPrefix(sql, `SELECT "id", "org_id", "slug" FROM "projects"`) {
			db.before = nil
			_, err := db.ExecContext(ctx, `DELETE FROM "projects" WHERE "id" = 1`)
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
	db := connect(t)
	tx, err := db.BeginTx(ctx, nil)
	is.NoErr(err)
	defer tx.Rollback()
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
	is.NoErr(tx.Commit())
	orgs, err := org.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(orgs), 1)
}

// includes and upserts use a savepoint on a connection, which may be in a
// transaction begun with SQL
func TestConnTx(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	conn, err := db.Conn(ctx)
	is.NoErr(err)
	defer conn.Close()
	_, err = conn.ExecContext(ctx, `BEGIN`)
	is.NoErr(err)
	row, err := org.Create(ctx, conn, org.New().Name("acme"))
	is.NoErr(err)
	_, err = project.UpsertManyByID(ctx, conn, project.New().ID(1).OrgID(row.ID).Slug("api"))
	is.NoErr(err)
	db.queries = nil
	row, err = org.FindByID(ctx, conn, row.ID, org.Include().Projects())
	is.NoErr(err)
	is.Equal(len(row.Projects), 1)
	is.Equal(db.queries, []string{
		`SAVEPOINT "_pogo"`,
		`SELECT "id", "name" FROM "orgs" WHERE "id" = ?1`,
		`SELECT "id", "org_id", "slug" FROM "projects" WHERE "org_id" IN (?1)`,
		`ROLLBACK TO "_pogo"`,
		`RELEASE "_pogo"`,
	})
	// still in the transaction, so it commits
	_, err = conn.ExecContext(ctx, `COMMIT`)
	is.NoErr(err)
	orgs, err := org.FindMany(ctx, db, org.Include().Projects())
	is.NoErr(err)
	is.Equal(len(orgs[0].Projects), 1)
	// without a transaction, the savepoint begins one
	_, err = cron.UpsertManyByJob(ctx, conn, cron.New().Job("standup"), cron.New().Job("report").ID(1))
	is.Equal(code(err), sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY)
	crons, err := cron.FindMany(ctx, conn)
	is.NoErr(err)
	is.Equal(len(crons), 0)
}

func TestWhereBelongsTo(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	createOrgs(t, db)
	lanes, err := lane.FindMany(t.Context(), db, lane.Where().Manager(member.Where().Name("ann")))
	is.NoErr(err)
	is.Equal(db.queries, []string{`SELECT "id", "project_id", "manager_id", "reviewer_id", "name" FROM "lanes" WHERE "manager_id" IN (SELECT "id" FROM "members" WHERE "name" = ?1)`})
	is.Equal(pluck(lanes, func(l *pogo.Lane) string { return l.Name }), []string{"todo"})
	// a foreign key to its own table
	cards, err := card.FindMany(t.Context(), db, card.Where().Parent(card.Where().Title("one")))
	is.NoErr(err)
	is.Equal(pluck(cards, func(c *pogo.Card) string { return c.Title }), []string{"two"})
	// members that don't manage a lane, although the done lane has no manager
	db.queries = nil
	members, err := member.FindMany(t.Context(), db, member.Where().Not(member.Where().LanesByManager(lane.Where())))
	is.NoErr(err)
	is.Equal(db.queries, []string{`SELECT "id", "org_id", "name" FROM "members" WHERE NOT ("id" IN (SELECT "manager_id" FROM "lanes" WHERE "manager_id" IS NOT NULL))`})
	is.Equal(pluck(members, func(m *pogo.Member) string { return m.Name }), []string{"bob"})
}

func TestWhereHasMany(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	createOrgs(t, db)
	// any project matches
	orgs, err := org.FindMany(ctx, db, org.Where().Projects(project.Where()))
	is.NoErr(err)
	is.Equal(db.queries, []string{`SELECT "id", "name" FROM "orgs" WHERE "id" IN (SELECT "org_id" FROM "projects")`})
	is.Equal(pluck(orgs, func(o *pogo.Org) string { return o.Name }), []string{"acme"})
	// has one
	members, err := member.FindMany(ctx, db, member.Where().Agent(agent.Where().Model("opus")))
	is.NoErr(err)
	is.Equal(pluck(members, func(m *pogo.Member) string { return m.Name }), []string{"ann"})
	// many to many
	db.queries = nil
	cards, err := card.FindMany(ctx, db, card.OrderBy().IDAsc(), card.Where().Labels(label.Where().Name("feature")))
	is.NoErr(err)
	is.Equal(db.queries, []string{`SELECT "id", "lane_id", "parent_id", "title" FROM "cards" WHERE "id" IN (SELECT "card_id" FROM "cards_labels" WHERE "label_id" IN (SELECT "id" FROM "labels" WHERE "name" = ?1)) ORDER BY "id" ASC`})
	is.Equal(pluck(cards, func(c *pogo.Card) string { return c.Title }), []string{"one", "two"})
}

func TestWhereNested(t *testing.T) {
	is := is.New(t)
	db := connect(t)
	createOrgs(t, db)
	// params are numbered in order through the subqueries
	where := org.Where().Name("acme").Projects(project.Where().SlugIn("api", "web").Lanes(lane.Where().Manager(member.Where().Name("ann"))))
	orgs, err := org.FindMany(t.Context(), db, where, org.Limit(5))
	is.NoErr(err)
	is.Equal(db.queries, []string{`SELECT "id", "name" FROM "orgs" WHERE "name" = ?1 AND "id" IN (SELECT "org_id" FROM "projects" WHERE "slug" IN (?2, ?3) AND "id" IN (SELECT "project_id" FROM "lanes" WHERE "manager_id" IN (SELECT "id" FROM "members" WHERE "name" = ?4))) LIMIT ?5`})
	is.Equal(len(orgs), 1)
	orgs, err = org.FindMany(t.Context(), db, org.Where().Projects(project.Where().Lanes(lane.Where().Manager(member.Where().Name("bob")))))
	is.NoErr(err)
	is.Equal(len(orgs), 0)
	// an Or in a subquery
	db.queries = nil
	orgs, err = org.FindMany(t.Context(), db, org.Where().Projects(project.Where().Or(project.Where().Slug("none"), project.Where().Slug("web"))))
	is.NoErr(err)
	is.Equal(db.queries, []string{`SELECT "id", "name" FROM "orgs" WHERE "id" IN (SELECT "org_id" FROM "projects" WHERE (("slug" = ?1) OR ("slug" = ?2)))`})
	is.Equal(pluck(orgs, func(o *pogo.Org) string { return o.Name }), []string{"acme"})
}

// filtering by an association is separate from including it
func TestWhereInclude(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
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
	db := connect(t)
	createOrgs(t, db)
	title := func(c *pogo.Card) string { return c.Title }
	// the newest card in each lane
	lanes, err := lane.FindMany(ctx, db, lane.OrderBy().IDAsc(), lane.Include().Cards(card.OrderBy().IDDesc(), card.Limit(1)))
	is.NoErr(err)
	is.Equal(db.queries[2], `SELECT "id", "lane_id", "parent_id", "title" FROM (SELECT *, row_number() OVER (PARTITION BY "lane_id" ORDER BY "id" DESC) AS "_pogo_row" FROM "cards" WHERE "lane_id" IN (?1, ?2)) AS "_pogo_rows" WHERE "_pogo_row" <= ?3 ORDER BY "id" DESC`)
	is.Equal(pluck(lanes[0].Cards, title), []string{"two"})
	is.Equal(pluck(lanes[1].Cards, title), []string{"three"})
	// params are numbered after the filters, and the offset is skipped first
	db.queries = nil
	lanes, err = lane.FindMany(ctx, db, lane.OrderBy().IDAsc(), lane.Include().Cards(card.Where().TitleNot("zero"), card.OrderBy().IDAsc(), card.Offset(1), card.Limit(1)))
	is.NoErr(err)
	is.Equal(db.queries[2], `SELECT "id", "lane_id", "parent_id", "title" FROM (SELECT *, row_number() OVER (PARTITION BY "lane_id" ORDER BY "id" ASC) AS "_pogo_row" FROM "cards" WHERE "lane_id" IN (?1, ?2) AND "title" != ?3) AS "_pogo_rows" WHERE "_pogo_row" > ?4 AND "_pogo_row" <= ?5 ORDER BY "id" ASC`)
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
	db := connect(t)
	createOrgs(t, db)
	name := func(l *pogo.Label) string { return l.Name }
	include := card.Include().Labels(label.Where().NameNot("chore"), label.OrderBy().NameAsc(), label.Limit(1))
	cards, err := card.FindMany(ctx, db, card.OrderBy().IDAsc(), include)
	is.NoErr(err)
	// the limit applies to each card's links, so only the labels in them are found
	is.Equal(db.queries[2], `SELECT "_pogo_parent", "_pogo_child" FROM (SELECT *, row_number() OVER (PARTITION BY "_pogo_parent" ORDER BY "name" ASC) AS "_pogo_row" FROM "labels" JOIN (SELECT "card_id" AS "_pogo_parent", "label_id" AS "_pogo_child" FROM "cards_labels" WHERE "card_id" IN (?1, ?2, ?3)) AS "_pogo_join" ON "_pogo_join"."_pogo_child" = "labels"."id" WHERE "name" != ?4) AS "_pogo_rows" WHERE "_pogo_row" <= ?5 ORDER BY "name" ASC`)
	is.Equal(db.queries[3], `SELECT "id", "name" FROM "labels" WHERE "id" IN (?1, ?2) AND "name" != ?3 ORDER BY "name" ASC`)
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
	db := connect(t)
	createOrgs(t, db)
	_, err := db.ExecContext(t.Context(), `DROP TABLE "lanes"`)
	is.NoErr(err)
	_, err = org.FindMany(t.Context(), db, org.Include().Projects(project.Include().Lanes()))
	is.True(err != nil)
	is.Equal(err.Error(), `pogo: unable to find org: include Org.Projects: include Project.Lanes: SQL logic error: no such table: lanes (1)`)
}

// negative limits and offsets in an include don't panic
func TestIncludeLimitNegative(t *testing.T) {
	is := is.New(t)
	db := connect(t)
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
