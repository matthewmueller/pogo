package sqlitego

import (
	"embed"
	"errors"
	"log/slog"
	"path"
	"slices"
	"strings"

	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/internal/gotext"
	"github.com/matthewmueller/pogo/internal/imports"
	"github.com/matthewmueller/text"
)

//go:embed *.gotext
var fsys embed.FS

func New(log *slog.Logger) *Generator {
	return &Generator{log}
}

type Generator struct {
	log *slog.Logger
}

var _ pogo.Generator = (*Generator)(nil)

// Generate the client in a single package, named for the last element of the
// import path
func (g *Generator) Generate(importPath string, catalog *pogo.Catalog) ([]*pogo.File, error) {
	pkg := path.Base(importPath)
	templates, err := gotext.Parse(fsys)
	if err != nil {
		return nil, err
	}
	tables := make([]*Table, len(catalog.Tables))
	for i, table := range catalog.Tables {
		tables[i] = &Table{table: table}
	}
	for _, table := range tables {
		table.Includes = includes(g.log, table.table, tables)
	}
	templates.Add(&gotext.File{
		Path:     "pogo.go",
		Template: "pogo.gotext",
		Data: &File{
			Package: pkg,
			Tables:  tables,
		},
	})
	for _, table := range tables {
		for _, column := range table.Columns() {
			if column.Fallback() {
				g.log.Warn("sqlitego: no Go type for column, using string", "table", table.table.Name, "column", column.Name(), "type", column.TypeName())
			}
		}
		templates.Add(&gotext.File{
			Path:     strings.ToLower(text.Snake(table.table.Name)) + ".go",
			Template: "table.gotext",
			Data: &File{
				Package: pkg,
				Table:   table,
			},
		})
	}
	return templates.Generate()
}

// File is the template data for a generated Go file
type File struct {
	Package string
	Tables  []*Table // set for pogo.go
	Table   *Table   // set for table files
}

// Example is the table that the package docs use as an example, which is the
// first one with includes, or else the first one. It's nil without tables.
func (f *File) Example() *Table {
	if i := slices.IndexFunc(f.Tables, func(table *Table) bool { return len(table.Includes) > 0 }); i >= 0 {
		return f.Tables[i]
	}
	if len(f.Tables) > 0 {
		return f.Tables[0]
	}
	return nil
}

// JSON is true if a table has a JSON column, whose inputs are marshaled
func (f *File) JSON() bool {
	return slices.ContainsFunc(f.Tables, func(table *Table) bool {
		return slices.ContainsFunc(table.Columns(), (*Column).JSONInput)
	})
}

// Time is true if a table has a date or timestamp column, whose inputs are
// written in SQLite's format
func (f *File) Time() bool {
	return slices.ContainsFunc(f.Tables, func(table *Table) bool {
		return slices.ContainsFunc(table.Columns(), (*Column).TimeInput)
	})
}

// Imports used by the table file
func (f *File) Imports() []*imports.Import {
	set := imports.New()
	// always used by table.gotext
	set.AddStd("context", "fmt", "slices", "strings")
	for _, column := range f.Table.Columns() {
		if path := column.goType().importPath; path != "" {
			set.AddStd(path)
		}
	}
	return set.List()
}

// TODO: scaffold models like postgresgo once the client is a package per table
func (g *Generator) Scaffold(dir, clientDir, importPath string, catalog *pogo.Catalog) error {
	return errors.New("sqlitego: models not implemented yet")
}
