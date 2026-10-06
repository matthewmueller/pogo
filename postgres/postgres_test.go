package postgres_test

import (
	"errors"
	"os"
	"testing"

	"github.com/matryer/is"
	"github.com/matthewmueller/logs"
	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/internal/golden"
	"github.com/matthewmueller/pogo/postgres"
)

//go:generate go tool migrate reset --db $TEST_POSTGRES_URL --dir ../migrate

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
