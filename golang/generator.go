package golang

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/matthewmueller/pogo"
)

func New(log *slog.Logger) *Generator {
	return &Generator{log}
}

type Generator struct {
	log *slog.Logger
}

var _ pogo.Generator = (*Generator)(nil)

func (g *Generator) Generate(ctx context.Context, schema *pogo.Schema, to pogo.FS) error {
	fmt.Println("generating code...")
	return nil
}
