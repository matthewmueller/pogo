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

// Generator generates a client from the catalog. The import path is where
// the client's root package is imported from, whose last element is its name.
type Generator interface {
	Generate(importPath string, catalog *Catalog) ([]*File, error)
}
