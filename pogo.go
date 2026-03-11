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

type Generator interface {
	Generate(schema *Schema) ([]*File, error)
}
