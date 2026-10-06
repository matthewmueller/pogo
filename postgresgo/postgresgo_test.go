package postgresgo_test

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matryer/is"
	"github.com/matthewmueller/logs"
	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/internal/golden"
	"github.com/matthewmueller/pogo/postgres"
	"github.com/matthewmueller/pogo/postgresgo"
	"github.com/matthewmueller/pogo/registry"
	"github.com/matthewmueller/pogo/types"
)

//go:generate go tool migrate reset --db $TEST_POSTGRES_URL --dir ../migrate
//go:generate go run ../cmd/pogo generate go $TEST_POSTGRES_URL --outdir ./internal/pogo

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

func TestGenerateConflict(t *testing.T) {
	is := is.New(t)
	id := &pogo.Column{Name: "id", Type: &types.Int32{}}
	catalog := &pogo.Catalog{
		Tables: []*pogo.Table{
			{Name: "big", Columns: []*pogo.Column{id}},
			{Name: "bigs", Columns: []*pogo.Column{id}},
		},
	}
	_, err := postgresgo.New(logs.Default()).Generate("pogo", catalog)
	is.True(err != nil)
	is.Equal(err.Error(), strings.Join([]string{
		"pogo: Big is declared in both big.go and bigs.go",
		"pogo: Bigs is declared in both big.go and bigs.go",
		"pogo: BigsTable is declared in both big.go and bigs.go",
		"pogo: BigsInput is declared in both big.go and bigs.go",
		"pogo: BigsCondition is declared in both big.go and bigs.go",
		"pogo: BigsWhere is declared in both big.go and bigs.go",
		"pogo: BigsOrder is declared in both big.go and bigs.go",
	}, "\n"))
}

func TestGenerateColumnConflict(t *testing.T) {
	is := is.New(t)
	catalog := &pogo.Catalog{
		Tables: []*pogo.Table{{
			Name: "teams",
			Columns: []*pogo.Column{
				{Name: "id", Type: &types.Int32{}},
				{Name: "id_in", Type: &types.Int32{}},
			},
		}},
	}
	_, err := postgresgo.New(logs.Default()).Generate("pogo", catalog)
	is.True(err != nil)
	is.Equal(err.Error(), "pogo: TeamsWhere.IDIn is declared twice in teams.go")
}

func TestGenerateFallback(t *testing.T) {
	is := is.New(t)
	log := new(bytes.Buffer)
	vector := registry.New().Get("public", "vector")
	catalog := &pogo.Catalog{
		Tables: []*pogo.Table{{
			Name: "items",
			Columns: []*pogo.Column{
				{Name: "id", Type: &types.Int32{}},
				{Name: "embedding", Type: vector},
			},
		}},
	}
	files, err := postgresgo.New(slog.New(slog.NewTextHandler(log, nil))).Generate("pogo", catalog)
	is.NoErr(err)
	is.Equal(len(files), 2)
	is.True(strings.Contains(log.String(), `msg="postgresgo: no Go type for column, using string" table=items column=embedding type=public.vector`))
	is.True(strings.Contains(string(files[1].Data), `Embedding string`))
	is.True(strings.Contains(string(files[1].Data), `"embedding"::text`))
}

// JSON keys aren't Go identifiers, so keywords like type aren't renamed
func TestGenerateJSONKeys(t *testing.T) {
	is := is.New(t)
	catalog := &pogo.Catalog{
		Tables: []*pogo.Table{{
			Name: "items",
			Columns: []*pogo.Column{
				{Name: "type", Type: &types.String{}},
				{Name: "default", Type: &types.String{}},
				{Name: "TeamName", Type: &types.String{}},
			},
		}},
	}
	files, err := postgresgo.New(logs.Default()).Generate("pogo", catalog)
	is.NoErr(err)
	code := string(files[1].Data)
	is.True(strings.Contains(code, "Type     string `json:\"type,omitzero\"`"))
	is.True(strings.Contains(code, "Default  string `json:\"default,omitzero\"`"))
	is.True(strings.Contains(code, "TeamName string `json:\"team_name,omitzero\"`"))
}
