# 0.13.0 / 2026-12-21

- add: `ExecUpdateMany`, `ExecUpdateAll`, `ExecDeleteMany` and `ExecDeleteAll` on each table package, which run bulk updates and deletes without `RETURNING *` and return `(rowsAffected int64, err error)` (e.g. `deleted, err := timer.ExecDeleteMany(ctx, db, where)`)
- add: optional `OrderBy`, `Limit` and Postgres row locks (`ForUpdate`, etc.) on `UpdateMany`, `ExecUpdateMany`, `DeleteMany` and `ExecDeleteMany` (e.g. `job.ExecUpdateMany(ctx, db, input, where, job.OrderBy().ExpiresAtAsc(), job.Limit(500))`), using a primary-key subquery on Postgres and SQLite
- add: `pogo lint` checks for `ExecUpdateMany`, `ExecUpdateAll` and `ExecDeleteMany`, plus reporting `Include`, `Offset`, `Limit` without `OrderBy` and `OrderBy` without `Limit` on updates and deletes

# 0.12.0 / 2026-11-29

- add `pogo.Creatable`, which the inputs of every table satisfy with `Create(ctx, db) error`, so rows of several tables can be created together (e.g. `for _, input := range inputs { err = input.Create(ctx, db) }` to seed a test)
- **BREAKING:** a column named `create` doesn't generate, since its setter collides with `Input.Create`

# 0.11.0 / 2026-11-28

- **BREAKING:** Postgres queries qualify tables and enum casts with their schema (e.g. `"public"."teams"`), so a different `search_path` at runtime can't pick another schema's table. Changing the `search_path` no longer switches a client between schemas
- fix `Contains`, `StartsWith`, `EndsWith` and their `Not` filters treating `%`, `_` and `\` in the value as wildcards (e.g. `NameStartsWith("my_")` found `myXapi`). The pattern is bound as one param, so SQLite can also search a `NOCASE` index with `StartsWith`
- fix SQL for table, column and enum names that contain `"`, and generated code for enum labels that contain `"` or `\`
- fix the SQLite inspector skipping tables whose names start with `sqlite` (e.g. `sqlites`)

# 0.10.0 / 2026-11-28

- **BREAKING:** rename the command from `pogo2` to `pogo` (e.g. `go install github.com/matthewmueller/pogo/cmd/pogo@latest`, `go tool pogo generate`, `pogo lint ./...`)
- pogo2 now lives at `github.com/matthewmueller/pogo` and replaces the generator from 0.0.6. Coming from 0.0.6:
  - **BREAKING:** `pogo --db <url> --dir <dir>` is now `pogo generate <url> -o <dir>`. The url still defaults to `$DATABASE_URL` and the directory to `internal/pogo`
  - **BREAKING:** remove `--schema`. Postgres tables are found in the connection's `search_path`, and the generated SQL doesn't name a schema
  - **BREAKING:** every function takes a `context.Context` first (e.g. `user.FindMany(ctx, db, ...)`)
  - **BREAKING:** rows live in the root package, and each table's package aliases its row (e.g. `user.User` is `pogo.User`)
  - **BREAKING:** `NewFilter()` is `Where()`, `NewOrder().CreatedAt(user.DESC)` is `OrderBy().CreatedAtDesc()`, `Insert` and `InsertMany` are `Create` and `CreateMany`, and `pogo.DB` is `pogo.Tx`
  - **BREAKING:** remove the `Err<Row>NotFound` errors and `pogo.IsNoRows`. Check with `pogo.IsNotFound(err)`
  - **BREAKING:** remove `Update` and `Delete`, which changed every matching row but returned only the first. `UpdateMany` and `DeleteMany` require a filter, and `UpdateAll` and `DeleteAll` change every row
  - **BREAKING:** `Upsert` is `UpsertBy<Key>` for each primary key and unique constraint (e.g. `user.UpsertByID(ctx, db, input)`)
  - **BREAKING:** SQLite clients use `database/sql` with any driver (e.g. `modernc.org/sqlite`) instead of `mattn/go-sqlite3`
  - **BREAKING:** remove the `pogo.Log` query logger, `Decode` from rows, and `MarshalJSON`, `UnmarshalJSON`, `String` and `Insert` from inputs
  - add includes for belongs to, has one, has many and many to many, filters on related rows, `Or` and `Not`, per-table `Limit` and `Offset`, and row locks with `ForUpdate` and friends
  - add `UpsertMany<Key>`, `UpsertWith<Key>` and `FindOrCreate<Key>`
  - add `pogo lint`, `pogo inspect` and `pogo version`

# 0.9.0 / 2026-11-15

- **BREAKING:** remove models: `pogo2 generate -m` and the `Model[Row]` type in each table's package. Rows are read into the generated row types (e.g. `task.FindMany` returns `[]*pogo.Task`)
- **BREAKING:** `pogo.Table` takes one type parameter instead of two (e.g. `pogo.Table[Task]`)

# 0.8.0 / 2026-11-15

- **Breaking:** updates with an input that sets no columns lock the row and fire UPDATE triggers again, like any other update (e.g. `task.UpdateByID(ctx, db, id, task.New())`)
- **Breaking:** remove `Dialect.UpsertGenerated` and `Dialect.JSONEquality`, which had no effect
- **Breaking:** `Table.Subquery` takes whether the column can be NULL
- fix `Not` on a related-rows filter returning nothing when one of the related keys is NULL
- fix columns whose type is a domain over an array (e.g. `create domain ints as integer[]`) being left out
- fix inspecting databases whose object ids are above 2^31
- return a not found error instead of panicking when a trigger skips an inserted row
- fix includes and `ForUpdate` on a `*pgxpool.Conn` after running `BEGIN`
- fix a SQLite connection staying locked when the context is canceled at the end of a write
- inspect Postgres with a fixed number of queries instead of several per table

# 0.7.0 / 2026-10-11

- updates with an input that doesn't set any columns return the rows unchanged instead of an error, so a PATCH that only changes other tables works (e.g. `task.UpdateByID(ctx, db, id, input)`). They find the rows rather than updating them, so UPDATE triggers don't fire. `pogo2 lint` still reports inputs that never set a column, since they change nothing

# 0.6.0 / 2026-10-11

- add `pogo2 generate -v`, which logs the includes that were skipped (e.g. names that collide or foreign keys with more than one column). Without it they're no longer logged, since most schemas have a few. Warnings about models and fields are unchanged

# 0.5.0 / 2026-10-11

- add row locks to Postgres clients: `ForUpdate`, `ForNoKeyUpdate`, `ForShare` and `ForKeyShare`, with `NoWait` and `SkipLocked` (e.g. `job.Find(ctx, tx, job.Where().Status("queued"), job.ForUpdate().SkipLocked())`). Locks need a transaction, and lock included rows too, except with the include's `Limit`, `Offset` or `SkipLocked`
- **BREAKING:** Postgres tables named `locks`, `for_updates`, `for_no_key_updates`, `for_shares` or `for_key_shares` no longer alias their row in their package, since the lock functions use those names (e.g. `pogo.Lock` instead of `lock.Lock`)
- **BREAKING:** move the aliases of `-m` from the `pogo` package into the models' package as `pogo.go`, so controllers import one package and don't clash with `github.com/matthewmueller/pogo` (e.g. `model.IsNotFound(err)`, `db model.Tx`). The old package is deleted when you regenerate

# 0.4.0 / 2026-10-08

- add a `pogo` package next to the models with `-m`, which has the client's `Tx`, `IsNotFound` and enums for code outside the models, which can't import the client (e.g. `if pogo.IsNotFound(err)`)
- add a `model.go` to the models with `-m`, whose `Model` has a field for each model to pass to controllers (e.g. `m.Tasks.FindByID(ctx, db, id)`). Later runs add, rename and remove the fields of models along with their values in `New`, and leave your own fields and dependencies alone

# 0.3.0 / 2026-10-07

- add `Or` and `Not` to group filters, which are otherwise combined with AND (e.g. `org.Where().Name("acme").Or(org.Where().IDLt(10), org.Where().NameStartsWith("ac"))`)

# 0.2.1 / 2026-10-07

- add `pogo2 version`, which prints the version pogo was built from

# 0.2.0 / 2026-10-07

- breaking: generate a package per table (`task.FindMany(...)`), with rows in the root package, `OrderBy()` instead of `Order()` and a `Model[Row]` to embed for adding methods
- breaking: `pogo2 generate <url>` takes `--target` (default `go`) and `-o`/`--out` instead of the generator argument and `--outdir`
- add sqlite support (modernc) with the same api as postgres
- add `generate -m` to scaffold a model package per table, which follows its table when it's renamed or dropped
- `pogo2 lint` checks calls and rows through models, and `lint -v` prints what it checked
- smaller library api: `postgres.Inspect` or `sqlite.Inspect`, then `golang.New(log, dialect).Generate(dir, catalog)`

# 0.1.0 / 2026-10-06

- switch over to pogo2 for now
- lint empty filters, upserts missing their key, updates without columns and offsets without an order
- require a filter for UpdateMany and DeleteMany, and add UpdateAll and DeleteAll
- add pogo lint, which reports association fields read from rows that didn't include them
- limit many to many includes per parent in sql
- limit includes per parent, clearer include errors, readme and plan updates
- add includes derived from foreign keys, association filters and agent-friendly docs
- fix types across schemas, partitions, foreign keys outside the search path, postgresql urls and stale files
- fix enum arrays and json keys
- fix composite foreign keys
- reorder generated code, support json(any) as an input, types now fallback to strings
- formatting
- smarter upserts
- add support for upsertmany
- add upsertwith for custom updates, add find or create
- ports over the v1 tests
- add remaining methods
- implemented create and createmany
- add initial codegen for generating structs
- upgrade to newer version of Go
- start testing inspected code and generating go
- get generating all setup
- finish setting up postgres inspect
- added constraints, primary, unique, procedures and functions
- add logging
- add all the columns
- initial rewrite commit

# 0.0.5 / 2025-07-11

- pg: add filter support for All and Any for lists like text[]
- fix bigint and bigserial. simplify column query fixing deduped column.
- small improvement to gofmt error handling

# 0.0.4 / 2024-09-15

- run tests with pgx.Conn and pgxpool.Pool

# 0.0.3 / 2024-05-14

- upgrade to pgx/v5

# 0.0.2 / 2024-01-27

- switch default dir from pogo/ to internal/pogo

# 0.0.1 / 2024-01-27

- update makefile
- switch over to go/embed and rely less on goimport doing the right thing for tests

# 0.0.0 / 2022-10-16

- remove unused code
- add readme and license
- fix for sqlite relative paths. remove sqlite_icu tag support until I can figure out why it won't compile
- sqlite: ignore virtual tables and tables created to assist virtual tables. closes: #39
- sqlite: fix tests to work with the path being relative to cwd
- all: update dependencies and add go.mod
- add primary key upserts
- update templates
- fix for reserved names within a table name (e.g. frame_gotos)
- fix empty inserts
- update the templates file
- fix upserts with only one update. closes #32
- fix upserts with only one update. closes #32
- support an orders table
- support an orders table
- add support for bigints
- cleanup the sql queries
- only rely on goimports for formatting now. add pogo.IsNoRows(err)
- another test, prep for #28
- add more sqlite filter tests. fix time tests. HCMC => Berlin
- drop duplicate cascade
- order map keys, add composite primary keys
- update template
- sqlite: fix primary key index bug
- update makefile
- fix introspection failing on unnamed procedures. add failing test and todo to support uuids
- add failing test and todo to support uuids
- ensure insert is also working
- support the numeric type
- switch to pkg/errors
- UpsertBy(...) to Upsert(...)
- fix tests based on fresh database
- minor improvements based on usage
- remove the default schema in the CLI
- a few more fixes
- cleanup after all tests using defers
- finish sqlite bindings
- cleanup field
- fixes test bug
- trying to get tests working
- refactored coerce into a new schema type: DataType
- all ready for sqlite, need to plan a little bit though.
- postgres tests passing again
- everything setup to add postgres tests back in and start sqlite tests
- test finally passing
- major refactor, tests are setup, just need to fix them now
- prep for sqlite templates
- sqlite introspection working
- remove test
- test added models
- if In(...) or NotIn(...) is empty, we return no results
- don't fail on nil procedure names
- support citext
- cleanup datatype, add a test for filtering on a nullable foreign key
- error out for empty filters that accept spreads
- fix filtering by enum
- more specific install
- add nullable filters and fix time filters
- add: model.InsertMany
- support insertables
- fix: filters should have quotes around all tables
- remove queries. less useful now
- fix and test enums
- fix sorting for indexes
- fix up lint errors
- update readme example
- add an example
- cleanup
- update docs
- v6 is ready :-)
- fix in and added a bunch of other tests
- good progress today :-D
- pogo and model are rendering
- new and hopefully last pogo API finished up.
- add context, but don't use it quite yet
- don't add findby(PK). fix go type on find()
- findby to findwhere and simplify template generation logic
- update templates with new go-bindata
- remove unused var
- update to use new generator api
- ensure we always return an empty array if there are no results on FindMany and UpdateMany
- fix up the makefile and move outputs into \_examples
- v3 finally ready
- rewrote most of it
- not working
- not working at all, but we need to back out of this a bit
- remove metadata from binaries
- minor changes
- fix enums for new pgx version
- fix defer in builtins
- simplify enums and unquote schemas before comparison
- imports
- fix identifiers that have the same name as a go builtin (e.g. type)
- fix for absolute paths and schemas
- support tables with hyphens and test text[] arrays
- ready to go
- started standupsteammates many-to-many tests
- simplify upsert
- add tests for upsert
- finish team example tests
- cleanup + basic tests in place
- update templates
- inserts now tested. accessors can do custom logic inside templates
- started adding tests and making bugfixes
- new api
- new api in \_examples/pogo/team.go
- add new readme
- Merge branch 'v2'
- add new generated jack. update makefile
- remove jack tests and write generated tests
- go errors have been fixed
- finish remaining model parity with v1
- added enum and many-to-many
- rename to functions
- untested, but goimports works. basic CRUD complete
- move model to jack
- update readme
- fix templates for when tables start with c, i, or v
- update coerce for floats
- get rid of manually written guide models
- remove .DS_Store
- update readme
- add autogen examples
- update for empty result sets
- update the bin
- add findOne
- add update many and delete many
- use goimport for the indentation
- update template comment
- got findMany working, improved delete and fixed some other templates
- get upsert working
- support findByCol1AndCol2 when unique(col1, col2)
- tons of improvemnts as i'm building out tempo
- add findby{unique}
- update for tempo
- XOLog => DBLog
- working with basic team tests
- generating models that are correct :-)
- everything is rendering out, still some errors though
- manual model generation
- Initial commit
