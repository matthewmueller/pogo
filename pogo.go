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

// Generator generates a client from the catalog, and scaffolds a model in dir
// for each table that embeds it. The import path is where the client's root
// package is imported from, whose last element is its name. Scaffold runs
// before the client in clientDir is generated again, so it can see the
// previous client.
type Generator interface {
	Generate(importPath string, catalog *Catalog) ([]*File, error)
	Scaffold(dir, clientDir, importPath string, catalog *Catalog) error
}
