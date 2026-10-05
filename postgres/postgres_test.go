package postgres_test

import (
	"errors"
	"os"
	"testing"

	"github.com/matryer/is"
	"github.com/matthewmueller/logs"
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
