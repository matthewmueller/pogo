package golang_test

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matryer/is"
	"github.com/matthewmueller/diff"
	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/golang"
	"github.com/matthewmueller/pogo/postgres"
	"github.com/matthewmueller/pogo/sqlite"
	"github.com/matthewmueller/pogo/types"
)

// models makes dir the models' module, whose client is generated in
// internal/pogo (e.g. example.com/app/internal/model/internal/pogo)
func models(t testing.TB, dir string) {
	t.Helper()
	write(t, dir, "go.mod", "module example.com/app/internal/model\n")
}

// table with integer columns
func table(name string, columns ...string) *pogo.Table {
	table := &pogo.Table{Name: name}
	for _, column := range columns {
		table.Columns = append(table.Columns, &pogo.Column{Name: column, Type: &types.Int32{}})
	}
	return table
}

// scaffold the models of the tables in dir, along with their client in
// internal/pogo, whose packages the next scaffold matches renamed tables by
func scaffold(t testing.TB, dir string, tables ...*pogo.Table) {
	t.Helper()
	scaffoldDialect(t, postgres.Dialect, dir, tables...)
}

// scaffoldDialect scaffolds the models like scaffold for the dialect
func scaffoldDialect(t testing.TB, dialect *pogo.Dialect, dir string, tables ...*pogo.Table) {
	t.Helper()
	is := is.New(t)
	models(t, dir)
	generator := golang.New(slog.New(slog.DiscardHandler), dialect)
	generator.Models = true
	is.NoErr(generator.Generate(dir, &pogo.Catalog{Tables: tables}))
}

// write a file in dir
func write(t testing.TB, dir, path, code string) {
	t.Helper()
	is := is.New(t)
	is.NoErr(os.MkdirAll(filepath.Join(dir, filepath.Dir(path)), 0755))
	is.NoErr(os.WriteFile(filepath.Join(dir, path), []byte(code), 0644))
}

// read a file in dir
func read(t testing.TB, dir, path string) string {
	t.Helper()
	is := is.New(t)
	data, err := os.ReadFile(filepath.Join(dir, path))
	is.NoErr(err)
	return string(data)
}

// exists is true if the path in dir exists
func exists(t testing.TB, dir, path string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(dir, path))
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	is.New(t).NoErr(err)
	return true
}

// models embed their table's package, or the root package when the table's
// package can't alias its row (e.g. Input is the input builder)
func TestScaffold(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	log := new(bytes.Buffer)
	catalog := &pogo.Catalog{Tables: []*pogo.Table{table("teams", "id"), table("inputs", "id"), table("models", "id")}}
	models(t, dir)
	generator := golang.New(slog.New(slog.NewTextHandler(log, nil)), postgres.Dialect)
	generator.Models = true
	is.NoErr(generator.Generate(dir, catalog))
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
	diff.TestString(t, read(t, dir, "input/input.go"), `// Package input is the model of the `+"`inputs`"+` table, which adds methods to its rows and queries.
package input

import (
	"example.com/app/internal/model/internal/pogo"
	"example.com/app/internal/model/internal/pogo/input"
)

// New model of the `+"`inputs`"+` table
func New() *Model {
	return &Model{}
}

// Input is a row in the `+"`inputs`"+` table
type Input struct {
	pogo.Input
}

// Model of the `+"`inputs`"+` table
type Model struct {
	input.Model[Input]
}
`)
	// a model can't declare Model twice
	is.True(!exists(t, dir, "model"))
	is.True(strings.Contains(log.String(), `msg="golang: skipping model whose names collide" table=models package=model`))
}

// tasks is the model of the tasks table, with handwritten methods
const tasks = `// Package task is the model of the ` + "`tasks`" + ` table
package task

import "example.com/app/internal/model/internal/pogo/task"

// Task is a row in the ` + "`tasks`" + ` table
type Task struct {
	task.Task
}

// URL of the task
func (t *Task) URL() string {
	return "/tasks/" + t.Slug
}

type Model struct {
	task.Model[Task]
}

func (m *Model) Find(slug string) (*Task, error) {
	return &Task{Task: task.Task{Slug: slug}}, nil
}
`

// models are scaffolded once, and then they're yours
func TestScaffoldOnce(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	scaffold(t, dir, table("tasks", "id"))
	is.True(exists(t, dir, "task/task.go"))
	write(t, dir, "task/task.go", tasks)
	scaffold(t, dir, table("tasks", "id"))
	is.Equal(read(t, dir, "task/task.go"), tasks)
}

// a connected model is renamed when its table is replaced by a new table with
// most of its columns
func TestScaffoldRename(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	scaffold(t, dir, table("tasks", "id", "slug", "lane_id", "done"))
	write(t, dir, "task/task.go", tasks)
	write(t, dir, "task/other.go", "package task\n\nimport \"example.com/app/other\"\n\nvar _ = other.Task\n")
	// 4 of the 5 columns match
	scaffold(t, dir, table("todos", "id", "slug", "lane_id", "done", "due"))
	is.True(!exists(t, dir, "task"))
	diff.TestString(t, read(t, dir, "todo/todo.go"), `// Package todo is the model of the `+"`todos`"+` table
package todo

import "example.com/app/internal/model/internal/pogo/todo"

// Todo is a row in the `+"`todos`"+` table
type Todo struct {
	todo.Todo
}

// URL of the task
func (t *Todo) URL() string {
	return "/tasks/" + t.Slug
}

type Model struct {
	todo.Model[Todo]
}

func (m *Model) Find(slug string) (*Todo, error) {
	return &Todo{Todo: todo.Todo{Slug: slug}}, nil
}
`)
	// selectors of other packages aren't the row
	is.Equal(read(t, dir, "todo/other.go"), "package todo\n\nimport \"example.com/app/other\"\n\nvar _ = other.Task\n")
}

// tables with too few of the same columns are a drop and a create
func TestScaffoldRenameDifferent(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	scaffold(t, dir, table("tasks", "id", "slug", "lane_id"))
	write(t, dir, "task/task.go", tasks)
	// 2 of the 4 columns match
	scaffold(t, dir, table("todos", "id", "slug", "title", "body"))
	is.Equal(read(t, dir, "task/task.go"), tasks)
	is.True(exists(t, dir, "todo/todo.go"))
}

// a dropped table that matches more than one new table isn't renamed
func TestScaffoldRenameAmbiguous(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	scaffold(t, dir, table("tasks", "id", "slug"))
	write(t, dir, "task/task.go", tasks)
	scaffold(t, dir, table("todos", "id", "slug"), table("chores", "id", "slug"))
	is.Equal(read(t, dir, "task/task.go"), tasks)
	is.True(exists(t, dir, "todo/todo.go"))
	is.True(exists(t, dir, "chore/chore.go"))
}

// a rename doesn't replace a package that already exists
func TestScaffoldRenameExists(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	scaffold(t, dir, table("tasks", "id", "slug"))
	write(t, dir, "task/task.go", tasks)
	write(t, dir, "todo/todo.go", "package todo\n")
	scaffold(t, dir, table("todos", "id", "slug"))
	is.Equal(read(t, dir, "todo/todo.go"), "package todo\n")
	is.Equal(read(t, dir, "task/task.go"), tasks)
}

// models that embed more than their table's model are left alone
func TestScaffoldUnconnected(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	scaffold(t, dir, table("tasks", "id", "slug"), table("lanes", "id"))
	extra := "package task\n\nimport \"example.com/app/internal/model/internal/pogo/task\"\n\ntype Task struct {\n\ttask.Task\n}\n\ntype Model struct {\n\ttask.Model[Task]\n\tcache map[int]*Task\n}\n"
	write(t, dir, "task/task.go", extra)
	other := "package lane\n\nimport \"example.com/app/internal/model/internal/pogo/task\"\n\ntype Model struct {\n\ttask.Model[task.Task]\n}\n"
	write(t, dir, "lane/lane.go", other)
	// renamed
	scaffold(t, dir, table("todos", "id", "slug"), table("lanes", "id"))
	is.Equal(read(t, dir, "task/task.go"), extra)
	// dropped
	scaffold(t, dir, table("todos", "id", "slug"))
	is.Equal(read(t, dir, "lane/lane.go"), other)
}

// connected models of dropped tables are deleted while they're the scaffold,
// and kept once they have your code
func TestScaffoldDelete(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	scaffold(t, dir, table("tasks", "id"), table("lanes", "id"), table("cards", "id"))
	write(t, dir, "task/task.go", tasks)
	write(t, dir, "card/card_test.go", "package card\n")
	scaffold(t, dir, table("todos", "title"))
	is.Equal(read(t, dir, "task/task.go"), tasks)
	is.True(exists(t, dir, "card/card.go"))
	is.True(!exists(t, dir, "lane"))
	// the generated client in internal is never a model
	is.True(exists(t, dir, "internal/pogo/todo/todo.go"))
}

// models follow their tables in sqlite too, whose client scans rows through
// their fields
func TestScaffoldSQLiteRename(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	scaffoldDialect(t, sqlite.Dialect, dir, table("tasks", "id", "slug", "lane_id", "done"))
	write(t, dir, "task/task.go", read(t, dir, "task/task.go")+"\n// Done is true if the task is done\nfunc (t *Task) Done() bool {\n\treturn t.Task.Done != 0\n}\n")
	// 4 of the 5 columns match
	scaffoldDialect(t, sqlite.Dialect, dir, table("todos", "id", "slug", "lane_id", "done", "due"))
	is.True(!exists(t, dir, "task"))
	diff.TestString(t, read(t, dir, "todo/todo.go"), `// Package todo is the model of the `+"`todos`"+` table, which adds methods to its rows and queries.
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

// the models' pogo package has the client's Tx, IsNotFound and enums for code
// outside of the models, which can't import the client
func TestScaffoldAlias(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	models(t, dir)
	generator := golang.New(slog.New(slog.DiscardHandler), postgres.Dialect)
	generator.Models = true
	catalog := &pogo.Catalog{
		Enums:  []*types.Enum{{Name: "status", Values: []string{"todo", "in progress"}}},
		Tables: []*pogo.Table{table("tasks", "id")},
	}
	is.NoErr(generator.Generate(dir, catalog))
	alias := `// Code generated by pogo. DO NOT EDIT.

// Package pogo is the part of the client that code outside of the models can
// use, like a controller, since only the models can import the client itself.
package pogo

import "example.com/app/internal/model/internal/pogo"

// Tx runs the queries. It's [pogo.Tx].
type Tx = pogo.Tx

// IsNotFound returns true if the error is because no row matched, which Find
// and the FindBy, UpdateBy and DeleteBy methods of the models return
func IsNotFound(err error) bool {
	return pogo.IsNotFound(err)
}

// Status is the ` + "`status`" + ` enum type. Its values are the Status constants.
type Status = pogo.Status

const (
	// StatusTodo is the ` + "`todo`" + ` value of Status
	StatusTodo = pogo.StatusTodo
	// StatusInProgress is the ` + "`in progress`" + ` value of Status
	StatusInProgress = pogo.StatusInProgress
)
`
	diff.TestString(t, read(t, dir, "pogo/pogo.go"), alias)
	// it's regenerated, and isn't a model
	is.NoErr(generator.Generate(dir, catalog))
	diff.TestString(t, read(t, dir, "pogo/pogo.go"), alias)
	is.True(exists(t, dir, "task/task.go"))
}

// model.go groups the models, with a field for each one
func TestGroup(t *testing.T) {
	dir := t.TempDir()
	// models can't declare Model twice, so it isn't grouped
	scaffold(t, dir, table("teams", "id"), table("inputs", "id"), table("models", "id"))
	diff.TestString(t, read(t, dir, "model.go"), `// Package model groups the models, so they can be passed around together (e.g. to controllers).
package model

import (
	"example.com/app/internal/model/input"
	"example.com/app/internal/model/team"
)

// Model has a field for each model, so they can be passed around together.
// Pogo adds the fields of new models and removes the fields of deleted ones,
// and leaves your own fields alone.
type Model struct {
	Teams  *team.Model
	Inputs *input.Model
}

// New creates each model, in the order of Model's fields. Add the dependencies
// your models need as params and pass them on (e.g. task.New(db)), since pogo
// only adds and removes the models.
func New() *Model {
	return &Model{
		team.New(),
		input.New(),
	}
}
`)
}

// model.go with dependencies, which only the models' fields are changed in
const group = `// Package model groups the models
package model

import (
	"log/slog"

	"example.com/app/internal/model/task"
)

// Model of the app
type Model struct {
	Log *slog.Logger
	// Tasks of the app
	Tasks *task.Model // the tasks
}

// New Model
func New(log *slog.Logger) *Model {
	log.Info("loading models")
	return &Model{
		log,
		task.New(log),
	}
}
`

// model.go is yours, so only the fields of models are added and removed
func TestGroupSync(t *testing.T) {
	dir := t.TempDir()
	scaffold(t, dir, table("tasks", "id"))
	write(t, dir, "model.go", group)
	scaffold(t, dir, table("tasks", "id"), table("lanes", "id", "name"))
	diff.TestString(t, read(t, dir, "model.go"), `// Package model groups the models
package model

import (
	"log/slog"

	"example.com/app/internal/model/lane"
	"example.com/app/internal/model/task"
)

// Model of the app
type Model struct {
	Log *slog.Logger
	// Tasks of the app
	Tasks *task.Model // the tasks
	Lanes *lane.Model
}

// New Model
func New(log *slog.Logger) *Model {
	log.Info("loading models")
	return &Model{
		log,
		task.New(log),
		lane.New(),
	}
}
`)
	// the untouched task model is deleted with its table
	scaffold(t, dir, table("lanes", "id", "name"))
	diff.TestString(t, read(t, dir, "model.go"), `// Package model groups the models
package model

import (
	"log/slog"

	"example.com/app/internal/model/lane"
)

// Model of the app
type Model struct {
	Log   *slog.Logger
	Lanes *lane.Model
}

// New Model
func New(log *slog.Logger) *Model {
	log.Info("loading models")
	return &Model{
		log,
		lane.New(),
	}
}
`)
}

// a renamed model's field follows it, keeping what's passed to its New
func TestGroupRename(t *testing.T) {
	dir := t.TempDir()
	scaffold(t, dir, table("tasks", "id", "slug", "lane_id", "done"))
	write(t, dir, "model.go", group)
	scaffold(t, dir, table("todos", "id", "slug", "lane_id", "done", "due"))
	diff.TestString(t, read(t, dir, "model.go"), `// Package model groups the models
package model

import (
	"log/slog"

	"example.com/app/internal/model/todo"
)

// Model of the app
type Model struct {
	Log *slog.Logger
	// Tasks of the app
	Todos *todo.Model // the tasks
}

// New Model
func New(log *slog.Logger) *Model {
	log.Info("loading models")
	return &Model{
		log,
		todo.New(log),
	}
}
`)
}

// model.go with dependencies like group, whose values are keyed by field
const groupKeyed = `// Package model groups the models
package model

import (
	"log/slog"

	"example.com/app/internal/model/task"
)

// Model of the app
type Model struct {
	Log *slog.Logger
	// Tasks of the app
	Tasks *task.Model // the tasks
}

// New Model
func New(log *slog.Logger) *Model {
	log.Info("loading models")
	return &Model{
		Log:   log,
		Tasks: task.New(log),
	}
}
`

// the models' keyed values are added and removed too
func TestGroupSyncKeyed(t *testing.T) {
	dir := t.TempDir()
	scaffold(t, dir, table("tasks", "id"))
	write(t, dir, "model.go", groupKeyed)
	scaffold(t, dir, table("tasks", "id"), table("lanes", "id", "name"))
	diff.TestString(t, read(t, dir, "model.go"), `// Package model groups the models
package model

import (
	"log/slog"

	"example.com/app/internal/model/lane"
	"example.com/app/internal/model/task"
)

// Model of the app
type Model struct {
	Log *slog.Logger
	// Tasks of the app
	Tasks *task.Model // the tasks
	Lanes *lane.Model
}

// New Model
func New(log *slog.Logger) *Model {
	log.Info("loading models")
	return &Model{
		Log:   log,
		Tasks: task.New(log),
		Lanes: lane.New(),
	}
}
`)
	// the untouched task model is deleted with its table
	scaffold(t, dir, table("lanes", "id", "name"))
	diff.TestString(t, read(t, dir, "model.go"), `// Package model groups the models
package model

import (
	"log/slog"

	"example.com/app/internal/model/lane"
)

// Model of the app
type Model struct {
	Log   *slog.Logger
	Lanes *lane.Model
}

// New Model
func New(log *slog.Logger) *Model {
	log.Info("loading models")
	return &Model{
		Log:   log,
		Lanes: lane.New(),
	}
}
`)
}

// a renamed model's key follows it too
func TestGroupRenameKeyed(t *testing.T) {
	dir := t.TempDir()
	scaffold(t, dir, table("tasks", "id", "slug", "lane_id", "done"))
	write(t, dir, "model.go", groupKeyed)
	scaffold(t, dir, table("todos", "id", "slug", "lane_id", "done", "due"))
	diff.TestString(t, read(t, dir, "model.go"), `// Package model groups the models
package model

import (
	"log/slog"

	"example.com/app/internal/model/todo"
)

// Model of the app
type Model struct {
	Log *slog.Logger
	// Tasks of the app
	Todos *todo.Model // the tasks
}

// New Model
func New(log *slog.Logger) *Model {
	log.Info("loading models")
	return &Model{
		Log:   log,
		Todos: todo.New(log),
	}
}
`)
}

// the model of a dropped table that has your code is kept, along with its field
func TestGroupKeep(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	scaffold(t, dir, table("tasks", "id"))
	write(t, dir, "task/task.go", tasks)
	scaffold(t, dir, table("lanes", "id", "name"))
	is.True(exists(t, dir, "task/task.go"))
	diff.TestString(t, read(t, dir, "model.go"), `// Package model groups the models, so they can be passed around together (e.g. to controllers).
package model

import (
	"example.com/app/internal/model/lane"
	"example.com/app/internal/model/task"
)

// Model has a field for each model, so they can be passed around together.
// Pogo adds the fields of new models and removes the fields of deleted ones,
// and leaves your own fields alone.
type Model struct {
	Tasks *task.Model
	Lanes *lane.Model
}

// New creates each model, in the order of Model's fields. Add the dependencies
// your models need as params and pass them on (e.g. task.New(db)), since pogo
// only adds and removes the models.
func New() *Model {
	return &Model{
		task.New(),
		lane.New(),
	}
}
`)
}

// models are added to a compact model.go, and to its struct when New doesn't
// have a Model{...} to add them to
func TestGroupCompact(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	write(t, dir, "model.go", `package model

import "log/slog"

type Model struct{ Log *slog.Logger }

func New(log *slog.Logger) *Model { return &Model{Log: log} }
`)
	scaffold(t, dir, table("tasks", "id"))
	diff.TestString(t, read(t, dir, "model.go"), `package model

import (
	"example.com/app/internal/model/task"
	"log/slog"
)

type Model struct {
	Log   *slog.Logger
	Tasks *task.Model
}

func New(log *slog.Logger) *Model {
	return &Model{Log: log,
		Tasks: task.New(),
	}
}
`)
	write(t, dir, "model.go", "package model\n\ntype Model struct{}\n\nfunc New() *Model {\n\treturn new(Model)\n}\n")
	log := new(bytes.Buffer)
	models(t, dir)
	generator := golang.New(slog.New(slog.NewTextHandler(log, nil)), postgres.Dialect)
	generator.Models = true
	is.NoErr(generator.Generate(dir, &pogo.Catalog{Tables: []*pogo.Table{table("tasks", "id")}}))
	diff.TestString(t, read(t, dir, "model.go"), `package model

import "example.com/app/internal/model/task"

type Model struct {
	Tasks *task.Model
}

func New() *Model {
	return new(Model)
}
`)
	is.True(strings.Contains(log.String(), `msg="golang: added models to the Model struct in model.go, but New doesn't have a Model{...} to add them to"`))
}
