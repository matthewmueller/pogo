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
}

// Generator generates a client from the catalog, and scaffolds a model in dir
// for each table that embeds it. The import path is where the client's root
// package is imported from, whose last element is its name. Scaffold runs
// before the client in clientDir is generated again, so it can see the
// previous client.
type Generator interface {
	Generate(importPath string, catalog *Catalog) ([]*File, error)
	Scaffold(dir, clientDir, importPath string, catalog *Catalog) error
}
