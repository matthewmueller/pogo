package sqlitego

import (
	"errors"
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

func (g *Generator) Generate(importPath string, catalog *pogo.Catalog) ([]*pogo.File, error) {
	return nil, errors.New("sqlitego: not implemented yet")
}
