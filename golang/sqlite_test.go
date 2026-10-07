package golang_test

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
	"github.com/matthewmueller/pogo/golang"
	"github.com/matthewmueller/pogo/internal/golden"
	"github.com/matthewmueller/pogo/internal/registry"
	"github.com/matthewmueller/pogo/sqlite"
	"github.com/matthewmueller/pogo/types"
)

// sqliteImport is the import path of the generated sqlite client, which its
// integration tests use
const sqliteImport = "github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo"

// inspectSQLite inspects a database with the sqlite test schema
func inspectSQLite(t testing.TB) *pogo.Catalog {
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
	catalog, err := sqlite.Inspect(t.Context(), logs.Default(), path)
	is.NoErr(err)
	return catalog
}

func TestGenerateSQLite(t *testing.T) {
	is := is.New(t)
	files, err := golang.New(logs.Default(), sqlite.Dialect).Generate(sqliteImport, inspectSQLite(t))
	is.NoErr(err)
	dir := filepath.Join("internal", "sqlite", "internal", "pogo")
	generated := map[string]bool{}
	for _, file := range files {
		path := filepath.Join(dir, filepath.FromSlash(file.Path))
		is.NoErr(golden.Equal(string(file.Data), path))
		generated[path] = true
	}
	// files of tables that no longer exist are stale
	is.NoErr(filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if !generated[path] {
			return fmt.Errorf("%s is stale", path)
		}
		return nil
	}))
}

// columns without a Go type may hold values of any type in SQLite, so they're
// strings that can't be filtered or sorted
func TestGenerateSQLiteFallback(t *testing.T) {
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
	files, err := golang.New(slog.New(slog.NewTextHandler(log, nil)), sqlite.Dialect).Generate(sqliteImport, catalog)
	is.NoErr(err)
	is.True(strings.Contains(log.String(), `msg="golang: no Go type for column, using string" table=items column=location type=geometry`))
	is.True(strings.Contains(file(t, files, "row.go"), `Location string`))
	code := file(t, files, "item/item.go")
	is.True(!strings.Contains(code, `func (f *Filter) Location(`))
	is.True(!strings.Contains(code, `func (s *Sort) LocationAsc(`))
}

// includes that can't be named or keyed are skipped with a warning
func TestGenerateSQLiteIncludesSkipped(t *testing.T) {
	is := is.New(t)
	log := new(bytes.Buffer)
	_, err := golang.New(slog.New(slog.NewTextHandler(log, nil)), sqlite.Dialect).Generate(sqliteImport, inspectSQLite(t))
	is.NoErr(err)
	// rankings.host references hosts, but Host is already the column's field
	is.True(strings.Contains(log.String(), `msg="golang: skipping include whose name collides with a column, a filter or another include" table=rankings include=Host foreign_key=rankings_host_fkey`))
	is.True(strings.Contains(log.String(), `msg="golang: skipping includes for a foreign key with more than one column" table=variable_notes foreign_key=variable_notes_variable_name_variable_key_fkey`))
}

// SQLite doesn't have DEFAULT in VALUES, so columns without a default are NULL
// when other rows of an insert set them
func TestGenerateSQLiteDefaults(t *testing.T) {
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
	files, err := golang.New(logs.Default(), sqlite.Dialect).Generate(sqliteImport, catalog)
	is.NoErr(err)
	is.True(strings.Contains(file(t, files, "team/team.go"), "Defaults: []string{`NULL`, `(true)`},"))
}
