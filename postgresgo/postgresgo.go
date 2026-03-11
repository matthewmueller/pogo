package postgresgo

import (
	"embed"
	"log/slog"

	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/internal/template"
)

//go:embed *.gotext
var fsys embed.FS

var templates = template.MustParse(fsys)

func New(log *slog.Logger) *Generator {
	return &Generator{log}
}

type Generator struct {
	log *slog.Logger
}

var _ pogo.Generator = (*Generator)(nil)

func (g *Generator) Generate(schema *pogo.Schema) (files []*pogo.File, err error) {
	return templates.Generate(schema)
}
