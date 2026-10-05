package postgresgo_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/matryer/is"
	"github.com/matthewmueller/logs"
	"github.com/matthewmueller/pogo/internal/golden"
	"github.com/matthewmueller/pogo/postgres"
	"github.com/matthewmueller/pogo/postgresgo"
)

//go:generate go tool migrate reset --db $TEST_POSTGRES_URL --dir ../migrate

func getUrl() (string, error) {
	url, ok := os.LookupEnv("TEST_POSTGRES_URL")
	if !ok {
		return "", errors.New("TEST_POSTGRES_URL not set")
	}
	return url, nil
}

func TestGenerate(t *testing.T) {
	is := is.New(t)
	log := logs.Default()
	url, err := getUrl()
	is.NoErr(err)
	catalog, err := postgres.Inspect(t.Context(), log, url)
	is.NoErr(err)
	files, err := postgresgo.New(log).Generate("pogo", catalog)
	is.NoErr(err)
	for _, file := range files {
		is.NoErr(golden.Equal(string(file.Data), filepath.Join("internal", "pogo", file.Path)))
	}
}
