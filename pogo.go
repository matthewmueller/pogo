package pogo

import (
	"context"
)

type Inspector interface {
	Close() error
	Inspect(ctx context.Context) (*Catalog, error)
}

type File struct {
	Path string
	Data []byte
}

// Dialect describes the SQL of a database to the generators
type Dialect struct {
	Name            string // e.g. postgres, which picks the Go driver
	Arrays          bool   // params can be arrays, so IN is = ANY($1) instead of a list of params
	Defaults        bool   // VALUES accepts DEFAULT, instead of each column's default
	NullsFirst      bool   // NULLs sort first with ASC (SQLite) instead of last (Postgres)
	UpsertGenerated bool   // keys the database generates can be upserted by (SQLite's rowids)
	JSONEquality    bool   // jsonb compares by contents, so it has = and != filters (Postgres)
	Locks           bool   // rows can be locked with FOR UPDATE and the other locking clauses (Postgres)
}

// Generator generates a client in a directory from the catalog
type Generator interface {
	Generate(dir string, catalog *Catalog) error
}
