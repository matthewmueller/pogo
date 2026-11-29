package postgres_test

// These tests are ported from pogo v1's internal/postgres/generate_test.go to
// check that the generated code is at feature parity. Expectations are v1's
// JSON, except that empty arrays are now included (omitzero vs. omitempty).

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/matryer/is"
	"github.com/matthewmueller/diff"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/background"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/big"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/blog"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/convo"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/cron"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/event"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/exercise"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/framegoto"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/host"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/intabbrev"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/order"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/question"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/ranking"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/report"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/session"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/standup"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/standupteammate"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/team"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/teammate"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/variable"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/wdtopic"
)

// reset truncates the tables and seeds them with the SQL
func (db *testDB) reset(t testing.TB, tables, seed string) {
	t.Helper()
	is := is.New(t)
	_, err := db.Exec(t.Context(), `TRUNCATE `+tables+` RESTART IDENTITY CASCADE`)
	is.NoErr(err)
	if seed != "" {
		_, err = db.Exec(t.Context(), seed)
		is.NoErr(err)
	}
	db.queries = nil
}

// equalJSON checks that actual marshals to the expected JSON, ignoring key order
func equalJSON(t testing.TB, actual any, expect string) {
	t.Helper()
	is := is.New(t)
	normalize := func(data []byte) string {
		var v any
		is.NoErr(json.Unmarshal(data, &v))
		out, err := json.Marshal(v)
		is.NoErr(err)
		return string(out)
	}
	data, err := json.Marshal(actual)
	is.NoErr(err)
	diff.TestString(t, normalize(data), normalize([]byte(expect)))
}

const (
	twoTeams      = `insert into teams (token, team_name) values (11, 'a'), (22, 'b');`
	threeTeams    = `insert into teams (token, team_name) values (11, 'a'), (22, 'b'), (33, 'c');`
	twoTeammates  = `insert into teammates (team_id, slack_id, username, timezone) values (1, 'a', 'a', 'a'), (1, 'b', 'b', 'b');`
	threeCrons    = `insert into crons ("job", "frequency") values ('j1', '* * * * *'), ('j20', '* * * * 1-5'), ('j21', '* * * * 1-5');`
	oneVariable   = `insert into variables (name, key, value, email, count) values ('a', 'b', 'c', 'd', 0);`
	fourTopics    = `insert into wd_topics (id, aliases) values ('Q1', '{"Mars"}'), ('Q2', '{"Earth","Moon"}'), ('Q3', '{"Earth","Mars"}'), ('Q4', '{}');`
	standupReport = `
		insert into teams (token, team_name) values (11, 'a');
		insert into teammates (team_id, slack_id, username, timezone) values (1, 'a', 'a', 'a'), (1, 'b', 'b', 'b');
		insert into standups (team_id, "name", channel, "time", timezone) values (1, 'a', 'a', 'a', 'a');
		insert into reports (teammate_id, standup_id) values (1, 1), (1, 1);
		insert into reports (teammate_id, standup_id, status) values (1, 1, 'COMPLETE'), (2, 1, 'COMPLETE');
	`
	standupTeammates = `
		insert into teams (token, team_name) values (11, 'a');
		insert into teammates (team_id, slack_id, username, timezone) values (1, 'a', 'a', 'a'), (1, 'b', 'b', 'b'), (1, 'c', 'c', 'c');
		insert into standups (team_id, "name", channel, "time", timezone) values (1, 'a', 'a', 'a', 'a'), (1, 'b', 'b', 'a', 'a');
	`
)

func TestV1Teams(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	const tables = "teams"

	db.reset(t, tables, twoTeams)
	row, err := team.FindByID(ctx, db, 2)
	is.NoErr(err)
	equalJSON(t, row, `{"active":true,"cost_per_user":1,"free_teammates":4,"id":2,"scope":[],"team_name":"b","token":22}`)

	db.reset(t, tables, "")
	row, err = team.Create(ctx, db, team.New().Token(11).TeamName("1"))
	is.NoErr(err)
	equalJSON(t, row, `{"active":true,"cost_per_user":1,"free_teammates":4,"id":1,"scope":[],"team_name":"1","token":11}`)

	db.reset(t, tables, twoTeams)
	row, err = team.UpdateByID(ctx, db, 2, team.New().StripeID("stripey"))
	is.NoErr(err)
	equalJSON(t, row, `{"active":true,"cost_per_user":1,"free_teammates":4,"id":2,"scope":[],"stripe_id":"stripey","team_name":"b","token":22}`)

	db.reset(t, tables, twoTeams)
	row, err = team.UpdateByID(ctx, db, 2, team.New().StripeID("stripey").Active(false))
	is.NoErr(err)
	equalJSON(t, row, `{"cost_per_user":1,"free_teammates":4,"id":2,"scope":[],"stripe_id":"stripey","team_name":"b","token":22}`)

	db.reset(t, tables, twoTeams)
	teams, err := team.FindMany(ctx, db)
	is.NoErr(err)
	equalJSON(t, teams, `[{"active":true,"cost_per_user":1,"free_teammates":4,"id":1,"scope":[],"team_name":"a","token":11},{"active":true,"cost_per_user":1,"free_teammates":4,"id":2,"scope":[],"team_name":"b","token":22}]`)

	// v1's Update by a condition is UpdateMany
	db.reset(t, tables, threeTeams)
	teams, err = team.UpdateMany(ctx, db, team.New().TeamName("cool"), team.Where().TokenIn(11, 44))
	is.NoErr(err)
	equalJSON(t, teams, `[{"active":true,"cost_per_user":1,"free_teammates":4,"id":1,"scope":[],"team_name":"cool","token":11}]`)

	// v1's Update by a condition that matches nothing is UpdateBy a key
	db.reset(t, tables, `insert into teams (token, team_name) values (11, 'a');`)
	_, err = team.UpdateByToken(ctx, db, 10, team.New().Token(11))
	is.True(pogo.IsNotFound(err))
	is.Equal(err.Error(), "pogo: team not found")

	db.reset(t, tables, threeTeams)
	teams, err = team.UpdateMany(ctx, db, team.New().TeamName("cool"), team.Where().TokenIn(11, 22))
	is.NoErr(err)
	equalJSON(t, teams, `[{"active":true,"cost_per_user":1,"free_teammates":4,"id":1,"scope":[],"team_name":"cool","token":11},{"active":true,"cost_per_user":1,"free_teammates":4,"id":2,"scope":[],"team_name":"cool","token":22}]`)

	// empty in finds nothing
	db.reset(t, tables, twoTeams)
	teams, err = team.FindMany(ctx, db, team.Where().IDIn().TokenIn(11, 22))
	is.NoErr(err)
	equalJSON(t, teams, `[]`)

	// citext compares case insensitively
	db.reset(t, tables, `insert into teams (token, email, team_name) values (11, 'mattmuelle@gmail.com', 'a');`)
	row, err = team.Find(ctx, db, team.Where().Email("maTTMuelle@gmail.com"))
	is.NoErr(err)
	equalJSON(t, row, `{"active":true,"cost_per_user":1,"email":"mattmuelle@gmail.com","free_teammates":4,"id":1,"scope":[],"team_name":"a","token":11}`)
}

func TestV1Teammates(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	const tables = "teams, teammates"

	db.reset(t, tables, `insert into teams (token, team_name) values (11, 'a');`+twoTeammates)
	teammateRow, err := teammate.FindBySlackID(ctx, db, "b")
	is.NoErr(err)
	equalJSON(t, teammateRow, `{"id":2,"slack_id":"b","team_id":1,"timezone":"b","username":"b"}`)

	teammateRow, err = teammate.Find(ctx, db, teammate.Where().SlackIDIn("b", "c"))
	is.NoErr(err)
	equalJSON(t, teammateRow, `{"id":2,"slack_id":"b","team_id":1,"timezone":"b","username":"b"}`)

	db.reset(t, tables, twoTeams+twoTeammates)
	teammateRow, err = teammate.UpsertBySlackID(ctx, db, teammate.New().SlackID("b").TeamID(2).Username("b").Timezone("b"))
	is.NoErr(err)
	equalJSON(t, teammateRow, `{"id":2,"slack_id":"b","team_id":2,"timezone":"b","username":"b"}`)

	// v1's Upsert without the primary key created a row
	db.reset(t, tables, twoTeams+twoTeammates)
	teammateRow, err = teammate.UpsertBySlackID(ctx, db, teammate.New().SlackID("c").TeamID(2).Username("c").Timezone("c"))
	is.NoErr(err)
	equalJSON(t, teammateRow, `{"id":3,"slack_id":"c","team_id":2,"timezone":"c","username":"c"}`)
}

func TestV1Standups(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	const tables = "teams, teammates, standups, questions"

	// v1's FindByNameAndTeamID sorted the columns. Keys now follow the constraint.
	db.reset(t, tables, `
		insert into teams (token, team_name) values (11, 'a');
		insert into teammates (team_id, slack_id, username, timezone) values (1, 'a', 'a', 'a'), (1, 'b', 'b', 'b');
		insert into standups (team_id, "name", channel, "time", timezone) values (1, 'a', 'a', 'a', 'a'), (1, 'b', 'b', 'a', 'a');
	`)
	row, err := standup.FindByTeamIDAndName(ctx, db, 1, "b")
	is.NoErr(err)
	equalJSON(t, row, `{"channel":"b","id":2,"name":"b","team_id":1,"time":"a","timezone":"a"}`)

	db.reset(t, tables, twoTeams+`
		insert into standups (team_id, "name", channel, "time", timezone) values (2, 'a', 'a', 'a', 'a'), (2, 'b', 'b', 'b', 'b'), (1, 'c', 'c', 'c', 'c');
	`)
	standups, err := standup.FindMany(ctx, db, standup.Where().TeamID(2), standup.OrderBy().ChannelDesc())
	is.NoErr(err)
	equalJSON(t, standups, `[{"channel":"b","id":2,"name":"b","team_id":2,"time":"b","timezone":"b"},{"channel":"a","id":1,"name":"a","team_id":2,"time":"a","timezone":"a"}]`)

	db.reset(t, tables, `
		insert into teams (token, team_name) values (11, 'a');
		insert into standups (team_id, "name", channel, "time", timezone) values (1, 'a', 'a', 'a', 'a');
	`)
	questions, err := question.CreateMany(ctx, db,
		question.New().StandupID(1).Order(2).Question("what's my name?"),
		question.New().StandupID(1).Order(1).Question("what's my age?"),
	)
	is.NoErr(err)
	equalJSON(t, questions, `[{"id":1,"order":2,"question":"what's my name?","standup_id":1},{"id":2,"order":1,"question":"what's my age?","standup_id":1}]`)
}

func TestV1Blogs(t *testing.T) {
	is := is.New(t)
	db := connect(t, "blogs")
	_, err := blog.Find(t.Context(), db)
	is.True(pogo.IsNotFound(err))
	is.Equal(err.Error(), "pogo: blog not found")
}

func TestV1Reports(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	const tables = "teams, teammates, standups, posts, reports"

	db.reset(t, tables, standupReport)
	row, err := report.Find(ctx, db, report.Where().TeammateID(1), report.OrderBy().TimestampDesc())
	is.NoErr(err)
	equalJSON(t, row, `{"id":3,"standup_id":1,"status":"COMPLETE","teammate_id":1,"timestamp":3}`)

	reports, err := report.FindMany(ctx, db, report.Where().Status(pogo.ReportStatusAsked))
	is.NoErr(err)
	equalJSON(t, reports, `[{"id":1,"standup_id":1,"status":"ASKED","teammate_id":1,"timestamp":1},{"id":2,"standup_id":1,"status":"ASKED","teammate_id":1,"timestamp":2}]`)

	row, err = report.Find(ctx, db, report.Where().TeammateID(2).StandupID(1).TimestampGt(2), report.OrderBy().TimestampDesc())
	is.NoErr(err)
	equalJSON(t, row, `{"id":4,"standup_id":1,"status":"COMPLETE","teammate_id":2,"timestamp":4}`)

	// nullable foreign key
	db.reset(t, tables, `
		insert into teams (token, team_name) values (11, 'a');
		insert into teammates (team_id, slack_id, username, timezone) values (1, 'a', 'a', 'a'), (1, 'b', 'b', 'b');
		insert into standups (team_id, "name", channel, "time", timezone) values (1, 'a', 'a', 'a', 'a');
		insert into posts (standup_id) values (1), (1);
		insert into reports (teammate_id, standup_id, post_id) values (1, 1, 1), (1, 1, 2);
		insert into reports (teammate_id, standup_id, status) values (1, 1, 'COMPLETE'), (2, 1, 'COMPLETE');
	`)
	row, err = report.Find(ctx, db, report.Where().NullablePostID(nil).TeammateID(1))
	is.NoErr(err)
	equalJSON(t, row, `{"id":3,"standup_id":1,"status":"COMPLETE","teammate_id":1,"timestamp":3}`)
}

func TestV1StandupsTeammates(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	const tables = "teams, teammates, standups, standups_teammates"

	db.reset(t, tables, standupTeammates)
	standupTeammate, err := standupteammate.Create(ctx, db, standupteammate.New().StandupID(1).TeammateID(2).Status(pogo.StandupTeammateStatusActive).Time("1:00").Owner(true))
	is.NoErr(err)
	equalJSON(t, standupTeammate, `{"id":1,"owner":true,"standup_id":1,"status":"ACTIVE","teammate_id":2,"time":"01:00:00.000000"}`)

	db.reset(t, tables, standupTeammates)
	standupTeammate, err = standupteammate.UpsertByStandupIDAndTeammateID(ctx, db, standupteammate.New().StandupID(1).TeammateID(2).Time("1:00").Status(pogo.StandupTeammateStatusActive).Owner(true))
	is.NoErr(err)
	equalJSON(t, standupTeammate, `{"id":1,"owner":true,"standup_id":1,"status":"ACTIVE","teammate_id":2,"time":"01:00:00.000000"}`)

	const existing = `insert into standups_teammates (standup_id, teammate_id, "time", "status", owner) values (1, 2, '12:00', 'ACTIVE', false);`
	db.reset(t, tables, standupTeammates+existing)
	standupTeammate, err = standupteammate.UpsertByStandupIDAndTeammateID(ctx, db, standupteammate.New().StandupID(1).TeammateID(2).Time("1:00").Status(pogo.StandupTeammateStatusInvited).Owner(true))
	is.NoErr(err)
	equalJSON(t, standupTeammate, `{"id":1,"owner":true,"standup_id":1,"status":"INVITED","teammate_id":2,"time":"01:00:00.000000"}`)

	db.reset(t, tables, standupTeammates+existing)
	standupTeammate, err = standupteammate.UpdateByStandupIDAndTeammateID(ctx, db, 1, 2, standupteammate.New().Time("1:00").Owner(true))
	is.NoErr(err)
	equalJSON(t, standupTeammate, `{"id":1,"owner":true,"standup_id":1,"status":"ACTIVE","teammate_id":2,"time":"01:00:00.000000"}`)

	db.reset(t, tables, standupTeammates+`
		insert into standups_teammates (standup_id, teammate_id, "status", "time", owner) values (1, 1, 'ACTIVE', '12:00', false), (1, 3, 'ACTIVE', '1:00', true);
	`)
	standupTeammates, err := standupteammate.FindMany(ctx, db, standupteammate.Where().StandupID(1))
	is.NoErr(err)
	equalJSON(t, standupTeammates, `[{"id":1,"standup_id":1,"status":"ACTIVE","teammate_id":1,"time":"12:00:00.000000"},{"id":2,"owner":true,"standup_id":1,"status":"ACTIVE","teammate_id":3,"time":"01:00:00.000000"}]`)

	standupTeammate, err = standupteammate.Find(ctx, db, standupteammate.Where().Owner(true).StandupIDIn(1, 3))
	is.NoErr(err)
	equalJSON(t, standupTeammate, `{"id":2,"owner":true,"standup_id":1,"status":"ACTIVE","teammate_id":3,"time":"01:00:00.000000"}`)
}

func TestV1Crons(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	const tables = "crons"
	const twoCrons = `insert into crons ("job", "frequency") values ('j1', '* * * * *'), ('j2', '* * * * 1-5');`

	db.reset(t, tables, twoCrons)
	row, err := cron.DeleteByJob(ctx, db, "j2")
	is.NoErr(err)
	equalJSON(t, row, `{"frequency":"* * * * 1-5","id":2,"job":"j2"}`)

	db.reset(t, tables, twoCrons)
	row, err = cron.DeleteByID(ctx, db, 2)
	is.NoErr(err)
	equalJSON(t, row, `{"frequency":"* * * * 1-5","id":2,"job":"j2"}`)

	// v1's Delete by a condition is DeleteMany
	db.reset(t, tables, threeCrons)
	crons, err := cron.DeleteMany(ctx, db, cron.Where().JobContains("j1"))
	is.NoErr(err)
	equalJSON(t, crons, `[{"frequency":"* * * * *","id":1,"job":"j1"}]`)

	db.reset(t, tables, threeCrons)
	crons, err = cron.DeleteMany(ctx, db, cron.Where().JobStartsWith("j1"))
	is.NoErr(err)
	equalJSON(t, crons, `[{"frequency":"* * * * *","id":1,"job":"j1"}]`)

	db.reset(t, tables, threeCrons)
	crons, err = cron.DeleteMany(ctx, db, cron.Where().JobContains("2"))
	is.NoErr(err)
	equalJSON(t, crons, `[{"frequency":"* * * * 1-5","id":2,"job":"j20"},{"frequency":"* * * * 1-5","id":3,"job":"j21"}]`)

	db.reset(t, tables, threeCrons)
	row, err = cron.UpdateByID(ctx, db, 1, cron.New()) //pogo:ignore testing an input without columns
	is.NoErr(err)
	equalJSON(t, row, `{"frequency":"* * * * *","id":1,"job":"j1"}`)
	_, err = cron.UpdateByID(ctx, db, 4, cron.New()) //pogo:ignore testing an input without columns
	is.True(pogo.IsNotFound(err))

	db.reset(t, tables, threeCrons)
	row, err = cron.UpdateByID(ctx, db, 1, cron.New().NullableFrequency(nil))
	is.NoErr(err)
	equalJSON(t, row, `{"id":1,"job":"j1"}`)
}

// tables are qualified with their schema, so another search_path at runtime
// doesn't pick another schema's table with the same name
func TestV1SearchPath(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	_, err := db.Exec(ctx, `
		drop schema if exists jack cascade;
		create schema jack;
		create table jack.convos (like public.convos including all);
		insert into jack.convos ("user", "intent") values ('U0QS7USPJ', 'standup_join'), ('U0QS890N5', 'standup_join');
	`)
	is.NoErr(err)
	// t.Context() is canceled before cleanups run
	t.Cleanup(func() { db.Exec(context.Background(), `drop schema if exists jack cascade`) })
	url, err := getUrl()
	is.NoErr(err)
	config, err := pgxpool.ParseConfig(url)
	is.NoErr(err)
	config.ConnConfig.RuntimeParams["search_path"] = "jack"
	jack, err := pgxpool.NewWithConfig(ctx, config)
	is.NoErr(err)
	t.Cleanup(jack.Close)
	convos, err := convo.FindMany(ctx, jack, convo.Where().UserIn("U0QS7USPJ", "U0QS890N5"))
	is.NoErr(err)
	is.Equal(len(convos), 0)
	// jack.convos is untouched
	created, err := convo.Create(ctx, jack, convo.New().User("U0QS7USPK").Intent("standup_join"))
	is.NoErr(err)
	t.Cleanup(func() { db.Exec(context.Background(), `delete from public.convos where "user" = 'U0QS7USPK'`) })
	is.Equal(created.User, "U0QS7USPK")
	var count int
	is.NoErr(db.QueryRow(ctx, `select count(*) from jack.convos`).Scan(&count))
	is.Equal(count, 2)
}

func TestV1Events(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	const tables = "events"
	const row = `insert into events ("time") values ('2018-09-04 00:00:00+00');`
	find := func(where *event.Filter) string {
		t.Helper()
		row, err := event.Find(ctx, db, where)
		is.NoErr(err)
		*row.Time = row.Time.UTC()
		data, err := json.Marshal(row)
		is.NoErr(err)
		return string(data)
	}
	const expect = `{"id":1,"time":"2018-09-04T00:00:00Z"}`

	db.reset(t, tables, row)
	is.Equal(find(event.Where().TimeLte(time.Date(2018, 9, 5, 0, 0, 0, 0, time.UTC))), expect)
	is.Equal(find(event.Where().TimeLt(time.Date(2018, 9, 5, 0, 0, 0, 0, time.UTC))), expect)
	is.Equal(find(event.Where().TimeGte(time.Date(2018, 9, 2, 0, 0, 0, 0, time.UTC))), expect)
	is.Equal(find(event.Where().TimeGt(time.Date(2018, 9, 2, 0, 0, 0, 0, time.UTC))), expect)
	is.Equal(find(event.Where().Time(time.Date(2018, 9, 4, 0, 0, 0, 0, time.UTC))), expect)
	is.Equal(find(event.Where().TimeNot(time.Date(2018, 9, 5, 0, 0, 0, 0, time.UTC))), expect)

	// nullable times
	db.reset(t, tables, `insert into events ("time") values (NULL), (NULL), (NULL);`)
	events, err := event.FindMany(ctx, db, event.Where().NullableTime(nil))
	is.NoErr(err)
	equalJSON(t, events, `[{"id":1},{"id":2},{"id":3}]`)
	now := time.Date(2018, 9, 5, 0, 0, 0, 0, time.UTC)
	events, err = event.FindMany(ctx, db, event.Where().NullableTime(&now))
	is.NoErr(err)
	equalJSON(t, events, `[]`)
}

func TestV1Exercises(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)

	db.reset(t, "exercises", `insert into exercises (distance) values (12.213);`)
	row, err := exercise.Find(ctx, db, exercise.Where().Distance(12.213))
	is.NoErr(err)
	equalJSON(t, row, `{"distance":12.213,"id":1}`)

	db.reset(t, "exercises", "")
	row, err = exercise.Create(ctx, db, exercise.New().Distance(12.213))
	is.NoErr(err)
	equalJSON(t, row, `{"distance":12.213,"id":1}`)
}

// v1's variables tables didn't always have count, which is now required. The
// keys are also in constraint order instead of sorted (e.g. ByKeyAndName is
// ByNameAndKey).
func TestV1Variables(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	const tables = "variables"

	db.reset(t, tables, oneVariable)
	row, err := variable.FindByNameAndKey(ctx, db, "a", "b")
	is.NoErr(err)
	equalJSON(t, row, `{"email":"d","key":"b","name":"a","value":"c"}`)

	row, err = variable.FindByValueAndEmail(ctx, db, "c", "d")
	is.NoErr(err)
	equalJSON(t, row, `{"email":"d","key":"b","name":"a","value":"c"}`)

	db.reset(t, tables, oneVariable)
	row, err = variable.UpsertByNameAndKey(ctx, db, variable.New().Name("a").Key("b").Value("d").Email("e").Count(0))
	is.NoErr(err)
	equalJSON(t, row, `{"email":"e","key":"b","name":"a","value":"d"}`)

	db.reset(t, tables, oneVariable)
	row, err = variable.UpsertByNameAndKey(ctx, db, variable.New().Name("b").Key("b").Value("d").Email("e").Count(0))
	is.NoErr(err)
	equalJSON(t, row, `{"email":"e","key":"b","name":"b","value":"d"}`)

	db.reset(t, tables, oneVariable)
	row, err = variable.UpdateByNameAndKey(ctx, db, "a", "b", variable.New().Email("e"))
	is.NoErr(err)
	equalJSON(t, row, `{"email":"e","key":"b","name":"a","value":"c"}`)

	db.reset(t, tables, oneVariable)
	row, err = variable.UpdateByValueAndEmail(ctx, db, "c", "d", variable.New().Name("e"))
	is.NoErr(err)
	equalJSON(t, row, `{"email":"d","key":"b","name":"e","value":"c"}`)

	db.reset(t, tables, oneVariable)
	row, err = variable.DeleteByNameAndKey(ctx, db, "a", "b")
	is.NoErr(err)
	equalJSON(t, row, `{"email":"d","key":"b","name":"a","value":"c"}`)

	db.reset(t, tables, oneVariable)
	row, err = variable.DeleteByValueAndEmail(ctx, db, "c", "d")
	is.NoErr(err)
	equalJSON(t, row, `{"email":"d","key":"b","name":"a","value":"c"}`)

	db.reset(t, tables, "")
	row, err = variable.UpsertByNameAndKey(ctx, db, variable.New().Name("b").Key("a").Value("c").Email("d").Count(0))
	is.NoErr(err)
	equalJSON(t, row, `{"email":"d","key":"a","name":"b","value":"c"}`)

	db.reset(t, tables, "")
	row, err = variable.UpsertByNameAndKey(ctx, db, variable.New().Name("e").Key("a").Value("c").Email("d").Count(0))
	is.NoErr(err)
	equalJSON(t, row, `{"email":"d","key":"a","name":"e","value":"c"}`)

	db.reset(t, tables, oneVariable)
	row, err = variable.UpsertByValueAndEmail(ctx, db, variable.New().Value("c").Email("d").Name("a").Key("b").Count(1))
	is.NoErr(err)
	equalJSON(t, row, `{"count":1,"email":"d","key":"b","name":"a","value":"c"}`)

	db.reset(t, tables, oneVariable)
	row, err = variable.UpsertByValueAndEmail(ctx, db, variable.New().Value("c").Email("h").Name("d").Key("b").Count(1))
	is.NoErr(err)
	equalJSON(t, row, `{"count":1,"email":"h","key":"b","name":"d","value":"c"}`)
}

func TestV1Integers(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)

	db.reset(t, "big", "")
	bigRow, err := big.Create(ctx, db, big.New().Large(int64(123)))
	is.NoErr(err)
	equalJSON(t, bigRow, `{"id":1,"large":123}`)
	bigRow, err = big.FindByID(ctx, db, 1)
	is.NoErr(err)
	equalJSON(t, bigRow, `{"id":1,"large":123}`)

	db.reset(t, "intabbrev", "")
	intabbrevRow, err := intabbrev.Create(ctx, db, intabbrev.New().N(123))
	is.NoErr(err)
	equalJSON(t, intabbrevRow, `{"id":1,"n":123}`)
	intabbrevRow, err = intabbrev.FindByID(ctx, db, 1)
	is.NoErr(err)
	equalJSON(t, intabbrevRow, `{"id":1,"n":123}`)

	// "order" is a reserved word
	db.reset(t, "orders", `insert into orders (n) values (123);`)
	orderRow, err := order.FindByID(ctx, db, 1)
	is.NoErr(err)
	equalJSON(t, orderRow, `{"id":1,"n":123}`)
}

func TestV1Backgrounds(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)

	db.reset(t, "backgrounds", "")
	row, err := background.UpsertByBackgroundID(ctx, db, background.New().BackgroundID("1"))
	is.NoErr(err)
	equalJSON(t, row, `{"background_id":"1","id":1}`)

	db.reset(t, "backgrounds", `insert into backgrounds (background_id) values ('2');`)
	row, err = background.UpsertByBackgroundID(ctx, db, background.New().BackgroundID("2"))
	is.NoErr(err)
	equalJSON(t, row, `{"background_id":"2","id":1}`)

	// v1 created a backgrounds table with only an id. That's frame_gotos now.
	db.reset(t, "frame_gotos", "")
	frameGoto, err := framegoto.Create(ctx, db, framegoto.New())
	is.NoErr(err)
	equalJSON(t, frameGoto, `{"id":1}`)
}

// v1's hosts and rankings tables had fewer required columns
func TestV1Timestamps(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	now := time.Date(2018, 9, 5, 0, 0, 0, 0, time.UTC)

	db.reset(t, "hosts, rankings", "")
	hostRow, err := host.Create(ctx, db, host.New().Name("example.com").CrawlKey("example").CrawledAt(now).CreatedAt(now).UpdatedAt(now))
	is.NoErr(err)
	is.True(hostRow.CrawledAt.Equal(now))
	is.True(hostRow.CreatedAt.Equal(now))
	is.True(hostRow.UpdatedAt.Equal(now))
	is.Equal(hostRow.ID, int64(1))
	is.Equal(*hostRow.CrawlKey, "example")

	rankingRow, err := ranking.Create(ctx, db, ranking.New().Host(1).CrawlKey("example").CrawledAt(now).
		HarmonicRank(1).HarmonicValue(0.5).PagerankRank(2).PagerankValue(0.25))
	is.NoErr(err)
	is.True(rankingRow.CrawledAt.Equal(now))
	is.Equal(*rankingRow.Host, int64(1))
	is.Equal(*rankingRow.CrawlKey, "example")
	is.Equal(rankingRow.HarmonicValue, 0.5)
}

func TestV1Arrays(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t)
	db.reset(t, "wd_topics", fourTopics)
	find := func(filter *wdtopic.Filter) string {
		t.Helper()
		topics, err := wdtopic.FindMany(ctx, db, filter, wdtopic.OrderBy().IDAsc())
		is.NoErr(err)
		ids := make([]string, len(topics))
		for i, topic := range topics {
			ids[i] = topic.ID
		}
		return strings.Join(ids, ",")
	}
	is.Equal(find(wdtopic.Where().Aliases([]string{"Mars"})), "Q1")
	is.Equal(find(wdtopic.Where().AliasesNot([]string{"Mars"})), "Q2,Q3,Q4")
	is.Equal(find(wdtopic.Where().AliasesAll([]string{"Mars"})), "Q1,Q3")
	is.Equal(find(wdtopic.Where().AliasesAll([]string{"Mars", "Earth"})), "Q3")
	is.Equal(find(wdtopic.Where().AliasesAll([]string{})), "Q1,Q2,Q3,Q4")
	is.Equal(find(wdtopic.Where().AliasesAll([]string{"Venus"})), "")
	is.Equal(find(wdtopic.Where().AliasesNotAny([]string{"Mars"})), "Q2,Q4")
	is.Equal(find(wdtopic.Where().AliasesNotAny([]string{"Mars", "Earth"})), "Q4")
	is.Equal(find(wdtopic.Where().AliasesNotAny([]string{})), "Q1,Q2,Q3,Q4")
	is.Equal(find(wdtopic.Where().AliasesNotAny([]string{"Venus"})), "Q1,Q2,Q3,Q4")

	topics, err := wdtopic.FindMany(ctx, db, wdtopic.Where().AliasesNot([]string{"Mars"}), wdtopic.OrderBy().IDAsc())
	is.NoErr(err)
	equalJSON(t, topics, `[{"aliases":["Earth","Moon"],"id":"Q2"},{"aliases":["Earth","Mars"],"id":"Q3"},{"aliases":[],"id":"Q4"}]`)
}

func TestV1Sessions(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := connect(t, "sessions")
	row, err := session.Create(ctx, db, session.New().ID("sess1").Data([]byte("some data")).Expiry(1620000000))
	is.NoErr(err)
	equalJSON(t, row, `{"data":"c29tZSBkYXRh","expiry":1620000000,"id":"sess1"}`)
	row, err = session.FindByID(ctx, db, "sess1")
	is.NoErr(err)
	equalJSON(t, row, `{"data":"c29tZSBkYXRh","expiry":1620000000,"id":"sess1"}`)
}
