package postgres_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/matryer/is"
	"github.com/matthewmueller/logs"
	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/internal/golden"
	"github.com/matthewmueller/pogo/postgres"
	"github.com/matthewmueller/pogo/types"
)

//go:generate go tool migrate reset --db $TEST_POSTGRES_URL --dir ../internal/migrate

func getUrl() (string, error) {
	url, ok := os.LookupEnv("TEST_POSTGRES_URL")
	if !ok {
		return "", errors.New("TEST_POSTGRES_URL not set")
	}
	return url, nil
}

func TestInspect(t *testing.T) {
	is := is.New(t)
	log := logs.Default()
	url, err := getUrl()
	is.NoErr(err)
	catalog, err := postgres.Inspect(t.Context(), log, url)
	is.NoErr(err)
	is.NoErr(golden.Equal(catalog.String(), "testdata/expect.sql"))
}

func TestInspectCompositeForeignKey(t *testing.T) {
	is := is.New(t)
	url, err := getUrl()
	is.NoErr(err)
	catalog, err := postgres.Inspect(t.Context(), logs.Default(), url)
	is.NoErr(err)
	var notes *pogo.Table
	for _, table := range catalog.Tables {
		if table.Name == "variable_notes" {
			notes = table
		}
	}
	is.True(notes != nil)
	is.Equal(len(notes.ForeignKeys), 1)
	foreign := notes.ForeignKeys[0]
	names := func(columns []*pogo.Column) (names []string) {
		for _, column := range columns {
			names = append(names, column.Name)
		}
		return names
	}
	// each local column is paired with the column it references
	is.Equal(names(foreign.Columns), []string{"variable_name", "variable_key"})
	is.Equal(foreign.Reference.Table.Name, "variables")
	is.Equal(names(foreign.Reference.Columns), []string{"name", "key"})
}

func findTable(t testing.TB, catalog *pogo.Catalog, name string) *pogo.Table {
	t.Helper()
	for _, table := range catalog.Tables {
		if table.Name == name {
			return table
		}
	}
	return nil
}

func TestInspectSchemas(t *testing.T) {
	is := is.New(t)
	url, err := getUrl()
	is.NoErr(err)
	catalog, err := postgres.Inspect(t.Context(), logs.Default(), url)
	is.NoErr(err)
	tasks := findTable(t, catalog, "tasks")
	is.True(tasks != nil)
	// a mixed-case enum resolves, although format_type quotes its name
	state := tasks.Columns[1].Type.(*types.Ref)
	is.True(state.Resolved())
	is.Equal(state.Type().(*types.Enum).Name, "TaskState")
	// an enum outside the search path keeps its real schema
	is.Equal(tasks.Columns[2].Type.String(), "hidden.color")
	// the foreign key to a table outside the search path is skipped
	is.Equal(len(tasks.ForeignKeys), 0)
}

func TestInspectPartitions(t *testing.T) {
	is := is.New(t)
	url, err := getUrl()
	is.NoErr(err)
	catalog, err := postgres.Inspect(t.Context(), logs.Default(), url)
	is.NoErr(err)
	// partitions are part of their partitioned table
	is.True(findTable(t, catalog, "logs") != nil)
	is.Equal(findTable(t, catalog, "logs_2026"), nil)
	// the constraints that Postgres clones onto partitions are skipped
	notes := findTable(t, catalog, "log_notes")
	is.Equal(len(notes.ForeignKeys), 1)
	is.Equal(notes.ForeignKeys[0].Reference.Table.Name, "logs")
}

// columns and fields whose type is a domain over an array resolve to the
// domain's array, although the domain has no element type of its own
func TestInspectDomainArrays(t *testing.T) {
	is := is.New(t)
	url, err := getUrl()
	is.NoErr(err)
	db, err := pgx.Connect(t.Context(), url)
	is.NoErr(err)
	defer db.Close(context.Background())
	_, err = db.Exec(t.Context(), `
		drop schema if exists pogo_domain_arrays cascade;
		create schema pogo_domain_arrays;
		create domain pogo_domain_arrays.ints as integer[];
		create type pogo_domain_arrays.pair as (values pogo_domain_arrays.ints);
		create table pogo_domain_arrays.items (a pogo_domain_arrays.ints not null, b integer[]);
	`)
	is.NoErr(err)
	defer db.Exec(context.Background(), `drop schema pogo_domain_arrays cascade`)
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	catalog, err := postgres.Inspect(t.Context(), logs.Default(), url+sep+"search_path=pogo_domain_arrays")
	is.NoErr(err)
	items := findTable(t, catalog, "items")
	is.Equal(len(items.Columns), 2)
	is.Equal(items.Columns[0].Name, "a")
	is.Equal(items.Columns[0].Type.(*types.Ref).Type().String(), "int32[]")
	is.Equal(len(catalog.Composites), 1)
	is.Equal(len(catalog.Composites[0].Fields), 1)
}
