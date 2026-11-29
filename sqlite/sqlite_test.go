package sqlite_test

import (
	"bytes"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/matryer/is"
	"github.com/matthewmueller/logs"
	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/internal/golden"
	"github.com/matthewmueller/pogo/sqlite"
	"github.com/matthewmueller/pogo/types"
)

// create a database in a temporary directory from the SQL and return its path
func create(t testing.TB, schema string) string {
	t.Helper()
	is := is.New(t)
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := sql.Open("sqlite", path)
	is.NoErr(err)
	defer db.Close()
	_, err = db.ExecContext(t.Context(), schema)
	is.NoErr(err)
	return path
}

// inspect the test schema
func inspect(t testing.TB) *pogo.Catalog {
	t.Helper()
	is := is.New(t)
	schema, err := os.ReadFile(filepath.Join("testdata", "schema.sql"))
	is.NoErr(err)
	catalog, err := sqlite.Inspect(t.Context(), logs.Default(), create(t, string(schema)))
	is.NoErr(err)
	return catalog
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

func names(columns []*pogo.Column) (names []string) {
	for _, column := range columns {
		names = append(names, column.Name)
	}
	return names
}

func TestInspect(t *testing.T) {
	is := is.New(t)
	catalog := inspect(t)
	is.NoErr(golden.Equal(catalog.String(), "testdata/expect.sql"))
}

func TestInspectCompositeForeignKey(t *testing.T) {
	is := is.New(t)
	notes := findTable(t, inspect(t), "variable_notes")
	is.Equal(len(notes.ForeignKeys), 1)
	foreign := notes.ForeignKeys[0]
	// each local column is paired with the column it references
	is.Equal(names(foreign.Columns), []string{"variable_name", "variable_key"})
	is.Equal(foreign.Reference.Table.Name, "variables")
	is.Equal(names(foreign.Reference.Columns), []string{"name", "key"})
	is.Equal(*foreign.OnDelete, "CASCADE")
}

// a foreign key without columns references the primary key
func TestInspectForeignKeyToPrimaryKey(t *testing.T) {
	is := is.New(t)
	posts := findTable(t, inspect(t), "posts")
	is.Equal(len(posts.ForeignKeys), 1)
	is.Equal(posts.ForeignKeys[0].Name, "posts_blog_id_fkey")
	is.Equal(names(posts.ForeignKeys[0].Reference.Columns), []string{"id"})
}

// a foreign key to a table that doesn't exist is skipped
func TestInspectForeignKeyMissingTable(t *testing.T) {
	is := is.New(t)
	path := create(t, `create table posts (id integer primary key, blog_id integer references blogs (id))`)
	log := new(bytes.Buffer)
	catalog, err := sqlite.Inspect(t.Context(), slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})), path)
	is.NoErr(err)
	is.Equal(len(catalog.Tables[0].ForeignKeys), 0)
	is.True(bytes.Contains(log.Bytes(), []byte(`msg="sqlite: skipping foreign key to a table that doesn't exist" db=sqlite method=inspect table=posts foreign_key=posts_blog_id_fkey`)))
}

// virtual tables and the shadow tables that store their data are skipped
func TestInspectVirtualTables(t *testing.T) {
	is := is.New(t)
	catalog := inspect(t)
	is.True(findTable(t, catalog, "documents") != nil)
	is.Equal(findTable(t, catalog, "documents_fts"), nil)
	is.Equal(findTable(t, catalog, "documents_fts_data"), nil)
	is.Equal(findTable(t, catalog, "documents_fts_config"), nil)
}

// only SQLite's own tables are skipped, not ones that start with sqlite
func TestInspectSQLitePrefix(t *testing.T) {
	is := is.New(t)
	path := create(t, `create table sqlites (id integer primary key autoincrement); create table sqlite1 (id integer);`)
	catalog, err := sqlite.Inspect(t.Context(), logs.Default(), path)
	is.NoErr(err)
	is.True(findTable(t, catalog, "sqlites") != nil)
	is.True(findTable(t, catalog, "sqlite1") != nil)
	is.Equal(findTable(t, catalog, "sqlite_sequence"), nil)
}

// an INTEGER PRIMARY KEY is an alias for the rowid, which is never NULL
func TestInspectRowid(t *testing.T) {
	is := is.New(t)
	path := create(t, `
		create table a (id integer primary key, name text);
		create table b (id int primary key, name text);
		create table c (id integer primary key, name text) without rowid;
	`)
	catalog, err := sqlite.Inspect(t.Context(), logs.Default(), path)
	is.NoErr(err)
	is.Equal(catalog.Tables[0].Columns[0].Nullable, false)
	is.Equal(catalog.Tables[0].PrimaryKey.Name, "a_pkey")
	// only INTEGER is an alias
	is.Equal(catalog.Tables[1].Columns[0].Nullable, true)
	// WITHOUT ROWID tables need NOT NULL primary keys
	is.Equal(catalog.Tables[2].Columns[0].Nullable, false)
}

// unique indexes are keys like unique constraints, unless they're partial or
// on an expression
func TestInspectUniqueIndexes(t *testing.T) {
	is := is.New(t)
	accounts := findTable(t, inspect(t), "accounts")
	is.Equal(len(accounts.UniqueConstraints), 1)
	is.Equal(accounts.UniqueConstraints[0].Name, "accounts_email")
	is.Equal(names(accounts.UniqueConstraints[0].Columns), []string{"email"})
	standups := findTable(t, inspect(t), "standups")
	is.Equal(len(standups.UniqueConstraints), 2)
	is.Equal(standups.UniqueConstraints[0].Name, "standups_channel_key")
	is.Equal(standups.UniqueConstraints[1].Name, "standups_team_id_name_key")
	is.Equal(names(standups.UniqueConstraints[1].Columns), []string{"team_id", "name"})
}

func TestInspectGeneratedColumns(t *testing.T) {
	is := is.New(t)
	documents := findTable(t, inspect(t), "documents")
	is.Equal(names(documents.Columns), []string{"id", "title", "slug"})
	is.Equal(documents.Columns[2].Generated, byte('s'))
}

// convert the declared type by inspecting a table with a column of the type
func convert(t testing.TB, declared string) types.Type {
	t.Helper()
	is := is.New(t)
	path := filepath.Join(t.TempDir(), "convert.db")
	db, err := sql.Open("sqlite", path)
	is.NoErr(err)
	defer db.Close()
	_, err = db.ExecContext(t.Context(), "create table t (c "+declared+")")
	is.NoErr(err)
	catalog, err := sqlite.Inspect(t.Context(), logs.Default(), path)
	is.NoErr(err)
	return catalog.Tables[0].Columns[0].Type
}

func TestConvert(t *testing.T) {
	is := is.New(t)
	is.Equal(convert(t, "INTEGER"), &types.Int32{})
	is.Equal(convert(t, "bigint"), &types.Int64{})
	is.Equal(convert(t, "BOOLEAN"), &types.Bool{})
	is.Equal(convert(t, "real"), &types.Float64{})
	is.Equal(convert(t, "decimal(5, 3)"), &types.Decimal{Precision: 5, Scale: 3})
	is.Equal(convert(t, "VARCHAR(255)"), &types.String{Size: 255})
	is.Equal(convert(t, "character(2)"), &types.String{Size: 2, Fixed: true})
	is.Equal(convert(t, "blob"), &types.Bytes{})
	is.Equal(convert(t, "json"), &types.JSON{})
	is.Equal(convert(t, "datetime"), &types.Timestamp{})
	is.Equal(convert(t, "date"), &types.Date{})
	is.Equal(convert(t, "time"), &types.Time{})
}

// other names follow SQLite's affinity rules
func TestConvertAffinity(t *testing.T) {
	is := is.New(t)
	is.Equal(convert(t, "unsigned integer"), &types.Int64{})
	is.Equal(convert(t, "long varchar"), &types.String{})
	is.Equal(convert(t, "binary blob"), &types.Bytes{})
	is.Equal(convert(t, "floating"), &types.Float64{})
}

// types without an affinity are unresolved, so generators fall back to strings
func TestConvertUnresolved(t *testing.T) {
	is := is.New(t)
	is.True(types.Unresolved(convert(t, "geometry")))
	is.Equal(convert(t, "geometry").String(), "geometry")
	is.Equal(convert(t, "").String(), "any")
}
