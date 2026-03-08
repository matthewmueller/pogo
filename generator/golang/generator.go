package golang

import (
	"context"

	"github.com/matthewmueller/pogo"
)

func New() *Generator {
	return &Generator{}
}

type Generator struct {
}

var _ pogo.Generator = (*Generator)(nil)

func (g *Generator) Generate(ctx context.Context, schema *pogo.Catalog, to pogo.FS) error {
	return nil
}
