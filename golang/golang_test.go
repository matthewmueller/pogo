package golang_test

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matryer/is"
	"github.com/matthewmueller/logs"
	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/golang"
	"github.com/matthewmueller/pogo/internal/golden"
	"github.com/matthewmueller/pogo/internal/registry"
	"github.com/matthewmueller/pogo/postgres"
	"github.com/matthewmueller/pogo/types"
)

//go:generate go tool migrate reset --db $TEST_POSTGRES_URL --dir ../migrate
//go:generate go run ../cmd/pogo2 generate $TEST_POSTGRES_URL -o ./internal/postgres/internal/pogo

// importPath of the generated postgres client, which its integration tests use
const importPath = "github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo"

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
	files, err := golang.New(log, postgres.Dialect).Generate(importPath, catalog)
	is.NoErr(err)
	generated := map[string]bool{}
	for _, file := range files {
		path := filepath.Join("internal", "postgres", "internal", "pogo", filepath.FromSlash(file.Path))
		is.NoErr(golden.Equal(string(file.Data), path))
		generated[path] = true
	}
	// files of tables that no longer exist are stale
	is.NoErr(filepath.WalkDir(filepath.Join("internal", "postgres", "internal", "pogo"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if !generated[path] {
			return fmt.Errorf("%s is stale", path)
		}
		return nil
	}))
}

// file generated at the path
func file(t testing.TB, files []*pogo.File, path string) string {
	t.Helper()
	for _, file := range files {
		if file.Path == path {
			return string(file.Data)
		}
	}
	t.Fatalf("%s wasn't generated", path)
	return ""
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
	_, err := golang.New(logs.Default(), postgres.Dialect).Generate(importPath, catalog)
	is.True(err != nil)
	is.Equal(err.Error(), "golang: tables `big` and `bigs` are both package big")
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
	_, err := golang.New(logs.Default(), postgres.Dialect).Generate(importPath, catalog)
	is.True(err != nil)
	is.Equal(err.Error(), "pogo: Filter.IDIn is declared twice in team/team.go")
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
	files, err := golang.New(slog.New(slog.NewTextHandler(log, nil)), postgres.Dialect).Generate(importPath, catalog)
	is.NoErr(err)
	is.True(strings.Contains(log.String(), `msg="golang: no Go type for column, using string" table=items column=embedding type=public.vector`))
	is.True(strings.Contains(file(t, files, "row.go"), `Embedding string`))
	is.True(strings.Contains(file(t, files, "item/item.go"), `"embedding"::text`))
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
	files, err := golang.New(logs.Default(), postgres.Dialect).Generate(importPath, catalog)
	is.NoErr(err)
	code := file(t, files, "row.go")
	is.True(strings.Contains(code, "Type     string `json:\"type,omitzero\"`"))
	is.True(strings.Contains(code, "Default  string `json:\"default,omitzero\"`"))
	is.True(strings.Contains(code, "TeamName string `json:\"team_name,omitzero\"`"))
}

// includes that can't be named or keyed are skipped with a warning
func TestGenerateIncludesSkipped(t *testing.T) {
	is := is.New(t)
	url, err := getUrl()
	is.NoErr(err)
	catalog, err := postgres.Inspect(t.Context(), logs.Default(), url)
	is.NoErr(err)
	log := new(bytes.Buffer)
	_, err = golang.New(slog.New(slog.NewTextHandler(log, nil)), postgres.Dialect).Generate(importPath, catalog)
	is.NoErr(err)
	// rankings.host references hosts, but Host is already the column's field
	is.True(strings.Contains(log.String(), `msg="golang: skipping include whose name collides with a column, a filter or another include" table=rankings include=Host foreign_key=rankings_host_fkey`))
	is.True(strings.Contains(log.String(), `msg="golang: skipping includes for a foreign key with more than one column" table=variable_notes foreign_key=variable_notes_variable_name_variable_key_fkey`))
}

// includes need keys of the same Go type to match rows
func TestGenerateIncludeKeyTypes(t *testing.T) {
	is := is.New(t)
	id := &pogo.Column{Name: "id", Type: &types.Int64{}}
	posts := &pogo.Table{Name: "posts", Columns: []*pogo.Column{id}, PrimaryKey: &pogo.PrimaryKey{Columns: []*pogo.Column{id}}}
	postID := &pogo.Column{Name: "post_id", Type: &types.Int32{}}
	comments := &pogo.Table{
		Name:    "comments",
		Columns: []*pogo.Column{postID},
		ForeignKeys: []*pogo.ForeignKey{{
			Name:      "comments_post_id_fkey",
			Columns:   []*pogo.Column{postID},
			Reference: &pogo.ForeignReference{Table: posts, Columns: []*pogo.Column{id}},
		}},
	}
	log := new(bytes.Buffer)
	files, err := golang.New(slog.New(slog.NewTextHandler(log, nil)), postgres.Dialect).Generate(importPath, &pogo.Catalog{Tables: []*pogo.Table{comments, posts}})
	is.NoErr(err)
	is.True(strings.Contains(log.String(), `msg="golang: skipping include whose keys can't be matched" table=comments include=Post foreign_key=comments_post_id_fkey`))
	is.True(strings.Contains(log.String(), `msg="golang: skipping include whose keys can't be matched" table=posts include=Comments foreign_key=comments_post_id_fkey`))
	is.True(!strings.Contains(file(t, files, "row.go"), `db:"-"`))
}

// database comments document the rows and their fields
func TestGenerateComments(t *testing.T) {
	is := is.New(t)
	table, column := "Teams that use the app.\nOne per workspace.", "Name shown in the app."
	catalog := &pogo.Catalog{
		Tables: []*pogo.Table{{
			Name:    "teams",
			Comment: &table,
			Columns: []*pogo.Column{
				{Name: "id", Type: &types.Int32{}},
				{Name: "name", Type: &types.String{}, Comment: &column},
			},
		}},
	}
	files, err := golang.New(logs.Default(), postgres.Dialect).Generate(importPath, catalog)
	is.NoErr(err)
	code := file(t, files, "row.go")
	is.True(strings.Contains(code, "// Team is a row in the `teams` table, which package team queries.\n//\n// Teams that use the app.\n// One per workspace.\ntype Team struct {"))
	is.True(strings.Contains(code, "\t// Name shown in the app.\n\tName string `json:\"name,omitzero\"`"))
}
