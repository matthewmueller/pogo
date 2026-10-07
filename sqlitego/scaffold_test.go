package sqlitego_test

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/matryer/is"
	"github.com/matthewmueller/diff"
	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/sqlitego"
	"github.com/matthewmueller/pogo/types"
)

// modelImport is the import path of the client that the models embed
const modelImport = "example.com/app/internal/model/internal/pogo"

// table with integer columns
func table(name string, columns ...string) *pogo.Table {
	table := &pogo.Table{Name: name}
	for _, column := range columns {
		table.Columns = append(table.Columns, &pogo.Column{Name: column, Type: &types.Int32{}})
	}
	return table
}

// scaffold the models of the tables in dir like generate does, which then
// generates the client in internal/pogo, whose packages the next scaffold
// matches renamed tables by
func scaffold(t testing.TB, dir string, tables ...*pogo.Table) {
	t.Helper()
	is := is.New(t)
	generator := sqlitego.New(slog.New(slog.DiscardHandler))
	catalog := &pogo.Catalog{Tables: tables}
	clientDir := filepath.Join(dir, "internal", "pogo")
	is.NoErr(generator.Scaffold(dir, clientDir, modelImport, catalog))
	files, err := generator.Generate(modelImport, catalog)
	is.NoErr(err)
	is.NoErr(os.RemoveAll(clientDir))
	for _, file := range files {
		path := filepath.Join(clientDir, filepath.FromSlash(file.Path))
		is.NoErr(os.MkdirAll(filepath.Dir(path), 0755))
		is.NoErr(os.WriteFile(path, file.Data, 0644))
	}
}

// read a file in dir
func read(t testing.TB, dir, path string) string {
	t.Helper()
	is := is.New(t)
	data, err := os.ReadFile(filepath.Join(dir, path))
	is.NoErr(err)
	return string(data)
}

// models embed their table's package
func TestScaffold(t *testing.T) {
	dir := t.TempDir()
	scaffold(t, dir, table("teams", "id"))
	diff.TestString(t, read(t, dir, "team/team.go"), `// Package team is the model of the `+"`teams`"+` table, which adds methods to its rows and queries.
package team

import "example.com/app/internal/model/internal/pogo/team"

// New model of the `+"`teams`"+` table
func New() *Model {
	return &Model{}
}

// Team is a row in the `+"`teams`"+` table
type Team struct {
	team.Team
}

// Model of the `+"`teams`"+` table
type Model struct {
	team.Model[Team]
}
`)
}

// a connected model is renamed when its table is replaced by a new table with
// most of its columns
func TestScaffoldRename(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	scaffold(t, dir, table("tasks", "id", "slug", "lane_id", "done"))
	// your code moves with the model
	code := read(t, dir, "task/task.go") + "\n// Done is true if the task is done\nfunc (t *Task) Done() bool {\n\treturn t.Task.Done != 0\n}\n"
	is.NoErr(os.WriteFile(filepath.Join(dir, "task", "task.go"), []byte(code), 0644))
	// 4 of the 5 columns match
	scaffold(t, dir, table("todos", "id", "slug", "lane_id", "done", "due"))
	_, err := os.Stat(filepath.Join(dir, "task"))
	is.True(errors.Is(err, fs.ErrNotExist))
	is.Equal(read(t, dir, "todo/todo.go"), `// Package todo is the model of the `+"`todos`"+` table, which adds methods to its rows and queries.
package todo

import "example.com/app/internal/model/internal/pogo/todo"

// New model of the `+"`todos`"+` table
func New() *Model {
	return &Model{}
}

// Todo is a row in the `+"`todos`"+` table
type Todo struct {
	todo.Todo
}

// Model of the `+"`todos`"+` table
type Model struct {
	todo.Model[Todo]
}

// Done is true if the task is done
func (t *Todo) Done() bool {
	return t.Todo.Done != 0
}
`)
}
