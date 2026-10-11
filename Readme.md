# Pogo

Pogo generates a typed Go client from your Postgres or SQLite schema. Rows are plain structs, queries are typed per table, and related rows load with one query per association instead of one per row.

## Features

- A struct for each table, and a package for each table with functions to create, find, update, delete and upsert its rows
- Typed filters, sorts, limits and offsets that only compile with their own table
- Includes derived from foreign keys: belongs to, has one, has many and many to many
- Filters by related rows (e.g. orgs with a project named `api`)
- Doc comments on everything, including your database's `COMMENT ON` text

## Install

```sh
go install github.com/matthewmueller/pogo/cmd/pogo2@latest
```

## Example

Generate the client from a database into a directory of your Go module:

```sh
pogo2 generate postgres://localhost:5432/app -o internal/pogo
```

The root package holds the rows, enums and runtime, and each table gets a package named for its row in lowercase (e.g. `standups_teammates` is `standupteammate`):

```
internal/pogo/pogo.go       runtime: pogo.Tx, pogo.IsNotFound, ...
internal/pogo/enum.go       enums
internal/pogo/row.go        rows: pogo.Org, pogo.Project, ...
internal/pogo/org/org.go    functions: org.Create, org.FindMany, ...
```

Then query it with any `*pgx.Conn`, `*pgxpool.Pool` or `pgx.Tx`:

```go
acme, err := org.Create(ctx, db, org.New().Name("acme"))

orgs, err := org.FindMany(ctx, db,
	org.Where().NameStartsWith("ac"),
	org.OrderBy().NameAsc(),
	org.Limit(10),
)

acme, err = org.FindByID(ctx, db, acme.ID)
if pogo.IsNotFound(err) {
	// no org with that id
}
```

Name variables after what they hold (e.g. `acme`), not the package, so they don't shadow it.

Filters in a chain are combined with AND. Group them with `Or` and `Not`:

```go
// name = 'acme' AND (id < 10 OR name LIKE 'ac%')
orgs, err := org.FindMany(ctx, db, org.Where().Name("acme").Or(
	org.Where().IDLt(10),
	org.Where().NameStartsWith("ac"),
))

// NOT (name = 'acme' AND id = 1)
orgs, err = org.FindMany(ctx, db, org.Where().Not(org.Where().Name("acme").ID(1)))
```

### Includes

Include related rows with the rows you find. Each include runs one query, no matter how many rows were found, and fills a field on each row:

```go
orgs, err := org.FindMany(ctx, db, org.Include().Projects())
// orgs[0].Projects is []*pogo.Project
```

Includes take the related table's conditions, so they can filter, sort, limit and nest. `Limit` and `Offset` apply to each row's related rows:

```go
// each org's 3 newest projects, with each project's lanes and their managers
orgs, err := org.FindMany(ctx, db, org.Include().Projects(
	project.OrderBy().IDDesc(),
	project.Limit(3),
	project.Include().Lanes(lane.Include().Manager()),
))
```

A field that wasn't included is `nil`, and an included slice without rows is empty. With `omitzero` JSON tags, a row renders only what was included, and an empty include renders as `[]`. The queries read the same snapshot of the database, unless you pass your own transaction.

Filtering by related rows is separate from including them:

```go
// orgs with a project named api, each with all of its projects
orgs, err := org.FindMany(ctx, db,
	org.Where().Projects(project.Where().Slug("api")),
	org.Include().Projects(),
)
```

Foreign keys that can't be included are skipped, like ones whose include would have the same name as a column or another include. `pogo2 generate -v` logs them.

### Locks

Lock the rows you find until the transaction ends, so other transactions can't change them in between. Locks need a transaction:

```go
tx, err := db.Begin(ctx)
defer tx.Rollback(ctx)

// take the oldest queued job that no other worker has taken
next, err := job.Find(ctx, tx,
	job.Where().Status("queued"),
	job.OrderBy().IDAsc(),
	job.ForUpdate().SkipLocked(),
)
next, err = job.UpdateByID(ctx, tx, next.ID, job.New().Status("running"))
err = tx.Commit(ctx)
```

`ForUpdate`, `ForNoKeyUpdate`, `ForShare` and `ForKeyShare` are Postgres's lock strengths. Locks wait for rows that another transaction locked, unless they're `NoWait`, which returns an error, or `SkipLocked`, which skips them. A lock in an include locks the included rows too, but can't skip them, since they'd look like they don't exist, or lock them with the include's `Limit` or `Offset`.

### Models

Each table's package has a `Model[Row]` with its functions as methods, which return the rows as `Row`. Embed the row and the model in your own types to add methods to them:

```go
package task

import (
	"context"

	"example.com/app/internal/pogo"
	"example.com/app/internal/pogo/task"
)

type Task struct {
	task.Task
}

func (t *Task) URL() string {
	return "/tasks/" + t.Slug
}

type Model struct {
	task.Model[Task]
}

func (m *Model) Move(ctx context.Context, db pogo.Tx, id int, lane int) (*Task, error) {
	return m.UpdateByID(ctx, db, id, m.New().LaneID(lane))
}
```

Includes fill the fields of the embedded row. Fields that you add to the row need a `db:"-"` tag, since rows are read into its fields by position.

### Scaffolding models

`-m` (or `--model`) scaffolds a model like the one above for each table, for Postgres and SQLite, with the client inside the models so only they can use it:

```sh
pogo2 generate $DATABASE_URL -m
```

```
internal/model/internal/pogo/...   the client, regenerated every time
internal/model/task/task.go        the task model, scaffolded once and then yours
internal/model/model.go            every model in one struct, scaffolded once and then yours
internal/model/pogo.go             model.Tx, model.IsNotFound and enums, regenerated every time
```

`model.go` groups the models, so you can pass them around together (e.g. to controllers):

```go
type Model struct {
	Lanes *lane.Model
	Tasks *task.Model
}

func New() *Model {
	return &Model{
		lane.New(),
		task.New(),
	}
}
```

Add your own fields and pass your dependencies to `New` (e.g. `task.New(log)`). Later runs only add the fields of new models, rename the fields of renamed models and remove the fields of deleted ones, along with their values in `New`, leaving the rest alone.

Code outside the models, like a controller, can't import the client, so it queries through the models and uses the aliases in `pogo.go` for the rest:

```go
func (c *Controller) Show(ctx context.Context, db model.Tx, id int) (*task.Task, error) {
	t, err := c.Tasks.FindByID(ctx, db, id)
	if model.IsNotFound(err) {
		// no task with that id
	}
	return t, err
}
```

A model stays connected to its table while its `Model` struct only embeds the table's `Model` (e.g. `task.Model[Task]`). Connected models follow their table:

- **Renamed:** when a table disappears and a new table shares at least 75% of its columns, the model's package is moved and its package name, import and row type are renamed. The match uses the previous client, so it works after rebuilding the database.
- **Dropped:** the model is deleted while it's still the scaffold. Once you've added code, it's kept and stops compiling, so you can move what you need.

Models that embed anything else are never touched again.

### Lint

`pogo2 lint` reports association fields read from rows that didn't include them, updates and deletes without a filter, and other mistakes:

```sh
pogo2 lint ./...
```

### SQLite

Generate from a SQLite database file the same way:

```sh
pogo2 generate sqlite:app.db -o internal/pogo
```

The client has the same packages and API on top of `database/sql`, so query it with any `*sql.DB`, `*sql.Conn` or `*sql.Tx` opened with a SQLite driver like `modernc.org/sqlite`, which pogo uses itself. Where SQLite differs from Postgres:

- Unique indexes are keys too, unless they're partial or on an expression, so they get `FindBy`, `UpdateBy`, `DeleteBy` and `UpsertBy` methods.
- `INTEGER PRIMARY KEY` columns can be upserted by, since new rowids always come after the largest one.
- `Contains` and the other text filters use `LIKE`, which ignores the case of ASCII letters.
- NULLs sort first with `Asc`, so nullable columns have `AscNullsLast` and `DescNullsFirst` instead.
- JSON columns take any value, which is marshaled to text, and don't have filters.
- Tables without a primary key don't get a `rowid` field or keyed methods.
- Includes read in a transaction, so use WAL mode to keep them from blocking writes on other connections.
- Rows can't be locked, so there's no `ForUpdate`. Begin the transaction with `BEGIN IMMEDIATE` to keep other connections from writing until it ends.
- A model's row has to embed the table's row, since rows are read into the embedded row's fields.
- Times are written in SQLite's format, whatever the driver's own format is, so they compare with `CURRENT_TIMESTAMP` and work with SQLite's date functions. Timestamps are written in UTC, and dates in their own time zone.

For example, with `modernc.org/sqlite` in WAL mode:

```go
db, err := sql.Open("sqlite", "app.db?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
```

## TODO

### PostgreSQL

- [ ] Introspection
- [ ] Implement Create
- [ ] Add Range type
