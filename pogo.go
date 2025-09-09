package pogo

import (
	"context"

	"github.com/matthewmueller/virt"
)

type FS = virt.FS

type Client interface {
	Close() error
	Inspect(ctx context.Context) (*Schema, error)
	Generate(ctx context.Context, schema *Schema, to FS) error
}
