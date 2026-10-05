package postgresgo_test

import (
	"context"
	"encoding/json"
	"errors"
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
}

var _ pgx.QueryTracer = (*testDB)(nil)

func (db *testDB) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	db.queries = append(db.queries, data.SQL)
	return ctx
}

func (db *testDB) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {
}

// connect to the test database and truncate the tables
func connect(t testing.TB, tables ...string) *testDB {
	t.Helper()
	is := is.New(t)
	url, err := getUrl()
	is.NoErr(err)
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
	db.queries = nil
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
