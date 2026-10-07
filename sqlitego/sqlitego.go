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

// TODO: scaffold models like postgresgo once the client is generated
func (g *Generator) Scaffold(dir, clientDir, importPath string, catalog *pogo.Catalog) error {
	return errors.New("sqlitego: models not implemented yet")
}
