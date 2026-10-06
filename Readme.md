# Pogo

Pogo generates a typed Go client from your Postgres schema. Rows are plain structs, queries are typed per table, and related rows load with one query per association instead of one per row.

## Features

- A struct for each table and a value with methods to create, find, update, delete and upsert its rows
- Typed filters, sorts, limits and offsets that only compile with their own table
- Includes derived from foreign keys: belongs to, has one, has many and many to many
- Filters by related rows (e.g. orgs with a project named `api`)
- Doc comments on everything, including your database's `COMMENT ON` text

## Install

```sh
go install github.com/matthewmueller/pogo/cmd/pogo@latest
```

## Example

Generate the client from a database:

```sh
pogo generate go postgres://localhost:5432/app --outdir internal/pogo
```

Then query it with any `*pgx.Conn`, `*pgxpool.Pool` or `pgx.Tx`:

```go
org, err := pogo.Orgs.Create(ctx, db, pogo.Orgs.New().Name("acme"))

orgs, err := pogo.Orgs.FindMany(ctx, db,
	pogo.Orgs.Where().NameStartsWith("ac"),
	pogo.Orgs.Order().NameAsc(),
	pogo.Orgs.Limit(10),
)

org, err = pogo.Orgs.FindByID(ctx, db, org.ID)
if pogo.IsNotFound(err) {
	// no org with that id
}
```

### Includes

Include related rows with the rows you find. Each include runs one query, no matter how many rows were found, and fills a field on each row:

```go
orgs, err := pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Projects())
// orgs[0].Projects is []*pogo.Project
```

Includes take the related table's conditions, so they can filter, sort, limit and nest. `Limit` and `Offset` apply to each row's related rows:

```go
// each org's 3 newest projects, with each project's lanes and their managers
orgs, err := pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Projects(
	pogo.Projects.Order().IDDesc(),
	pogo.Projects.Limit(3),
	pogo.Projects.Include().Lanes(pogo.Lanes.Include().Manager()),
))
```

A field that wasn't included is `nil`, and an included slice without rows is empty. With `omitzero` JSON tags, a row renders only what was included, and an empty include renders as `[]`. The queries read the same snapshot of the database, unless you pass your own transaction.

Filtering by related rows is separate from including them:

```go
// orgs with a project named api, each with all of its projects
orgs, err := pogo.Orgs.FindMany(ctx, db,
	pogo.Orgs.Where().Projects(pogo.Projects.Where().Slug("api")),
	pogo.Orgs.Include().Projects(),
)
```

## TODO

### PostgreSQL

- [ ] Introspection
- [ ] Implement Create
- [ ] Add Range type

### SQLite
