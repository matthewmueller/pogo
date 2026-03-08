package pogo

import (
	"context"

	"github.com/matthewmueller/virt"
)

type FS = virt.FS

type Inspector interface {
	Close() error
	Inspect(ctx context.Context) (*Catalog, error)
}

type Generator interface {
	Generate(ctx context.Context, catalog *Catalog, to FS) error
}
