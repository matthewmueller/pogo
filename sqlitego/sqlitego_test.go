package sqlitego_test

import (
	"bytes"
	"database/sql"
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
	"github.com/matthewmueller/pogo/internal/golden"
	"github.com/matthewmueller/pogo/registry"
	"github.com/matthewmueller/pogo/sqlite"
	"github.com/matthewmueller/pogo/sqlitego"
	"github.com/matthewmueller/pogo/types"
)

// createDB creates a database with the test schema in a temporary directory
// and returns its path
func createDB(t testing.TB) string {
	t.Helper()
	is := is.New(t)
	schema, err := os.ReadFile(filepath.Join("..", "sqlite", "testdata", "schema.sql"))
	is.NoErr(err)
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := sql.Open("sqlite", path)
	is.NoErr(err)
	defer db.Close()
	_, err = db.ExecContext(t.Context(), string(schema))
	is.NoErr(err)
	return path
}

// inspect the test schema
func inspect(t testing.TB) *pogo.Catalog {
	t.Helper()
	is := is.New(t)
	catalog, err := sqlite.Inspect(t.Context(), logs.Default(), createDB(t))
	is.NoErr(err)
	return catalog
}

// importPath of the generated client in internal/pogo
const importPath = "github.com/matthewmueller/pogo/sqlitego/internal/pogo"

func TestGenerate(t *testing.T) {
	is := is.New(t)
	files, err := sqlitego.New(logs.Default()).Generate(importPath, inspect(t))
	is.NoErr(err)
	generated := map[string]bool{}
	for _, file := range files {
		path := filepath.Join("internal", "pogo", filepath.FromSlash(file.Path))
		is.NoErr(golden.Equal(string(file.Data), path))
		generated[path] = true
	}
	// files of tables that no longer exist are stale
	is.NoErr(filepath.WalkDir(filepath.Join("internal", "pogo"), func(path string, entry fs.DirEntry, err error) error {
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
	_, err := sqlitego.New(logs.Default()).Generate(importPath, catalog)
	is.True(err != nil)
	is.Equal(err.Error(), "sqlitego: tables `big` and `bigs` are both package big")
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
	_, err := sqlitego.New(logs.Default()).Generate(importPath, catalog)
	is.True(err != nil)
	is.Equal(err.Error(), "pogo: Filter.IDIn is declared twice in team/team.go")
}

func TestGenerateFallback(t *testing.T) {
	is := is.New(t)
	log := new(bytes.Buffer)
	catalog := &pogo.Catalog{
		Tables: []*pogo.Table{{
			Name: "items",
			Columns: []*pogo.Column{
				{Name: "id", Type: &types.Int32{}},
				{Name: "location", Type: registry.New().Get("", "geometry")},
			},
		}},
	}
	files, err := sqlitego.New(slog.New(slog.NewTextHandler(log, nil))).Generate(importPath, catalog)
	is.NoErr(err)
	is.True(strings.Contains(log.String(), `msg="sqlitego: no Go type for column, using string" table=items column=location type=geometry`))
	is.True(strings.Contains(file(t, files, "row.go"), `Location string`))
	// values of any type can't be filtered or sorted
	code := file(t, files, "item/item.go")
	is.True(!strings.Contains(code, `func (f *Filter) Location(`))
	is.True(!strings.Contains(code, `func (s *Sort) LocationAsc(`))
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
	files, err := sqlitego.New(logs.Default()).Generate(importPath, catalog)
	is.NoErr(err)
	code := file(t, files, "row.go")
	is.True(strings.Contains(code, "Type     string `json:\"type,omitzero\"`"))
	is.True(strings.Contains(code, "Default  string `json:\"default,omitzero\"`"))
	is.True(strings.Contains(code, "TeamName string `json:\"team_name,omitzero\"`"))
}

// includes that can't be named or keyed are skipped with a warning
func TestGenerateIncludesSkipped(t *testing.T) {
	is := is.New(t)
	log := new(bytes.Buffer)
	_, err := sqlitego.New(slog.New(slog.NewTextHandler(log, nil))).Generate(importPath, inspect(t))
	is.NoErr(err)
	// rankings.host references hosts, but Host is already the column's field
	is.True(strings.Contains(log.String(), `msg="sqlitego: skipping include whose name collides with a column, a filter or another include" table=rankings include=Host foreign_key=rankings_host_fkey`))
	is.True(strings.Contains(log.String(), `msg="sqlitego: skipping includes for a foreign key with more than one column" table=variable_notes foreign_key=variable_notes_variable_name_variable_key_fkey`))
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
	files, err := sqlitego.New(slog.New(slog.NewTextHandler(log, nil))).Generate(importPath, &pogo.Catalog{Tables: []*pogo.Table{comments, posts}})
	is.NoErr(err)
	is.True(strings.Contains(log.String(), `msg="sqlitego: skipping include whose keys can't be matched" table=comments include=Post foreign_key=comments_post_id_fkey`))
	is.True(strings.Contains(log.String(), `msg="sqlitego: skipping include whose keys can't be matched" table=posts include=Comments foreign_key=comments_post_id_fkey`))
	is.True(!strings.Contains(file(t, files, "row.go"), `db:"-"`))
}

// columns without a default are NULL when other rows of an insert set them
func TestGenerateDefaults(t *testing.T) {
	is := is.New(t)
	active := "true"
	catalog := &pogo.Catalog{
		Tables: []*pogo.Table{{
			Name: "teams",
			Columns: []*pogo.Column{
				{Name: "id", Type: &types.Int32{}},
				{Name: "active", Type: &types.Bool{}, Default: &active},
			},
		}},
	}
	files, err := sqlitego.New(logs.Default()).Generate(importPath, catalog)
	is.NoErr(err)
	is.True(strings.Contains(file(t, files, "team/team.go"), "Defaults: []string{`NULL`, `(true)`},"))
}
