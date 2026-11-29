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

//go:generate go tool migrate reset --db $TEST_POSTGRES_URL --dir ../internal/migrate
//go:generate go run ../cmd/pogo generate $TEST_POSTGRES_URL -o ./internal/postgres/internal/pogo

// importPath of the generated postgres client, which its integration tests use
const importPath = "github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo"

// debug logs the includes that are skipped
var debug = &slog.HandlerOptions{Level: slog.LevelDebug}

func getUrl() (string, error) {
	url, ok := os.LookupEnv("TEST_POSTGRES_URL")
	if !ok {
		return "", errors.New("TEST_POSTGRES_URL not set")
	}
	return url, nil
}

// generate the catalog in a temporary module, whose path is the client's
// import path, and return the generated files by their path
func generate(t testing.TB, generator *golang.Generator, importPath string, catalog *pogo.Catalog) (map[string]string, error) {
	t.Helper()
	is := is.New(t)
	dir := t.TempDir()
	is.NoErr(os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+importPath+"\n"), 0644))
	if err := generator.Generate(dir, catalog); err != nil {
		return nil, err
	}
	files := map[string]string{}
	is.NoErr(filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || path == filepath.Join(dir, "go.mod") {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		files[filepath.ToSlash(rel)] = string(data)
		return err
	}))
	return files, nil
}

// equal checks that the files are the goldens in dir, which has no other files
func equal(t testing.TB, files map[string]string, dir string) {
	t.Helper()
	is := is.New(t)
	for path, code := range files {
		is.NoErr(golden.Equal(code, filepath.Join(dir, filepath.FromSlash(path))))
	}
	// files of tables that no longer exist are stale
	is.NoErr(filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if _, ok := files[filepath.ToSlash(rel)]; !ok {
			return fmt.Errorf("%s is stale", path)
		}
		return nil
	}))
}

func TestGenerate(t *testing.T) {
	is := is.New(t)
	log := logs.Default()
	url, err := getUrl()
	is.NoErr(err)
	catalog, err := postgres.Inspect(t.Context(), log, url)
	is.NoErr(err)
	files, err := generate(t, golang.New(log, postgres.Dialect), importPath, catalog)
	is.NoErr(err)
	equal(t, files, filepath.Join("internal", "postgres", "internal", "pogo"))
}

// file generated at the path
func file(t testing.TB, files map[string]string, path string) string {
	t.Helper()
	code, ok := files[path]
	if !ok {
		t.Fatalf("%s wasn't generated", path)
	}
	return code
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
	_, err := generate(t, golang.New(logs.Default(), postgres.Dialect), importPath, catalog)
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
	_, err := generate(t, golang.New(logs.Default(), postgres.Dialect), importPath, catalog)
	is.True(err != nil)
	is.Equal(err.Error(), "pogo: Filter.IDIn is declared twice in team/team.go")
}

// a column named create collides with the input's Create method
func TestGenerateCreateConflict(t *testing.T) {
	is := is.New(t)
	catalog := &pogo.Catalog{
		Tables: []*pogo.Table{{
			Name: "teams",
			Columns: []*pogo.Column{
				{Name: "id", Type: &types.Int32{}},
				{Name: "create", Type: &types.Bool{}},
			},
		}},
	}
	_, err := generate(t, golang.New(logs.Default(), postgres.Dialect), importPath, catalog)
	is.True(err != nil)
	is.Equal(err.Error(), "pogo: Input.Create is declared twice in team/team.go")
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
	files, err := generate(t, golang.New(slog.New(slog.NewTextHandler(log, nil)), postgres.Dialect), importPath, catalog)
	is.NoErr(err)
	is.True(strings.Contains(log.String(), `msg="golang: no Go type for column, using string" table=items column=embedding type=public.vector`))
	is.True(strings.Contains(file(t, files, "row.go"), `Embedding string`))
	is.True(strings.Contains(file(t, files, "item/item.go"), `"embedding"::text`))
}

// quotes in names and enum labels are escaped for SQL and Go
func TestGenerateQuotes(t *testing.T) {
	is := is.New(t)
	mood := &types.Enum{Schema: "public", Name: `mood "x"`, Values: []string{`say "hi"`}}
	catalog := &pogo.Catalog{
		Enums: []*types.Enum{mood},
		Tables: []*pogo.Table{{
			Name: "items",
			Columns: []*pogo.Column{
				{Name: "id", Type: &types.Int32{}},
				{Name: `note "a"`, Type: &types.String{}},
				{Name: "moods", Type: &types.Array{Inner: mood}},
			},
		}},
	}
	files, err := generate(t, golang.New(logs.Default(), postgres.Dialect), importPath, catalog)
	is.NoErr(err)
	code := file(t, files, "item/item.go")
	is.True(strings.Contains(code, `"note ""a"""`))
	is.True(strings.Contains(code, `::text[]::"public"."mood ""x"""[]`))
	is.True(strings.Contains(file(t, files, "enum.go"), `MoodXSayHi = MoodX("say \"hi\"")`))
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
	files, err := generate(t, golang.New(logs.Default(), postgres.Dialect), importPath, catalog)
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
	_, err = generate(t, golang.New(slog.New(slog.NewTextHandler(log, debug)), postgres.Dialect), importPath, catalog)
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
	files, err := generate(t, golang.New(slog.New(slog.NewTextHandler(log, debug)), postgres.Dialect), importPath, &pogo.Catalog{Tables: []*pogo.Table{comments, posts}})
	is.NoErr(err)
	is.True(strings.Contains(log.String(), `msg="golang: skipping include whose keys can't be matched" table=comments include=Post foreign_key=comments_post_id_fkey`))
	is.True(strings.Contains(log.String(), `msg="golang: skipping include whose keys can't be matched" table=posts include=Comments foreign_key=comments_post_id_fkey`))
	is.True(!strings.Contains(file(t, files, "row.go"), `db:"-"`))
}

// includes named Or or Not collide with the where builder's methods
func TestGenerateIncludeReserved(t *testing.T) {
	is := is.New(t)
	id := &pogo.Column{Name: "id", Type: &types.Int32{}}
	ors := &pogo.Table{Name: "ors", Columns: []*pogo.Column{id}, PrimaryKey: &pogo.PrimaryKey{Columns: []*pogo.Column{id}}}
	orID := &pogo.Column{Name: "or_id", Type: &types.Int32{}}
	items := &pogo.Table{
		Name:    "items",
		Columns: []*pogo.Column{orID},
		ForeignKeys: []*pogo.ForeignKey{{
			Name:      "items_or_id_fkey",
			Columns:   []*pogo.Column{orID},
			Reference: &pogo.ForeignReference{Table: ors, Columns: []*pogo.Column{id}},
		}},
	}
	log := new(bytes.Buffer)
	_, err := generate(t, golang.New(slog.New(slog.NewTextHandler(log, debug)), postgres.Dialect), importPath, &pogo.Catalog{Tables: []*pogo.Table{items, ors}})
	is.NoErr(err)
	is.True(strings.Contains(log.String(), `msg="golang: skipping include whose name collides with a column, a filter or another include" table=items include=Or foreign_key=items_or_id_fkey`))
}

// tables named like the lock functions and type don't collide with them
func TestGenerateLockNames(t *testing.T) {
	is := is.New(t)
	tables := make([]*pogo.Table, 0, 5)
	for _, name := range []string{"locks", "for_updates", "for_no_key_updates", "for_shares", "for_key_shares"} {
		tables = append(tables, &pogo.Table{Name: name, Columns: []*pogo.Column{{Name: "id", Type: &types.Int32{}}}})
	}
	files, err := generate(t, golang.New(logs.Default(), postgres.Dialect), importPath, &pogo.Catalog{Tables: tables})
	is.NoErr(err)
	code := file(t, files, "lock/lock.go")
	is.True(!strings.Contains(code, "type Lock = pogo.Lock"))
	is.True(strings.Contains(code, "type Lock pogo.Locks[pogo.Lock]"))
}

// updates without columns set the first column that can be set to itself,
// skipping identity columns that are always generated and computed columns
func TestGenerateTouch(t *testing.T) {
	is := is.New(t)
	tables := []*pogo.Table{
		{Name: "events", Columns: []*pogo.Column{
			{Name: "id", Type: &types.Int64{}, Identity: 'a'},
			{Name: "total", Type: &types.Int64{}, Generated: 's'},
			{Name: "name", Type: &types.String{}},
		}},
		{Name: "counters", Columns: []*pogo.Column{
			{Name: "id", Type: &types.Int64{}, Identity: 'a'},
		}},
	}
	files, err := generate(t, golang.New(logs.Default(), postgres.Dialect), importPath, &pogo.Catalog{Tables: tables})
	is.NoErr(err)
	is.True(strings.Contains(file(t, files, "event/event.go"), "Touch:    `\"name\"`,"))
	// without a column to set, the rows are found instead
	is.True(!strings.Contains(file(t, files, "counter/counter.go"), "Touch:"))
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
	files, err := generate(t, golang.New(logs.Default(), postgres.Dialect), importPath, catalog)
	is.NoErr(err)
	code := file(t, files, "row.go")
	is.True(strings.Contains(code, "// Team is a row in the `teams` table, which package team queries.\n//\n// Teams that use the app.\n// One per workspace.\ntype Team struct {"))
	is.True(strings.Contains(code, "\t// Name shown in the app.\n\tName string `json:\"name,omitzero\"`"))
}
