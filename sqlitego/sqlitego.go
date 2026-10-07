package sqlitego

import (
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"slices"

	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/internal/gotext"
	"github.com/matthewmueller/pogo/internal/imports"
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

// Generate the root package at the import path, which has the rows and
// runtime, and a package for each table in its directory
func (g *Generator) Generate(importPath string, catalog *pogo.Catalog) ([]*pogo.File, error) {
	templates, err := gotext.Parse(fsys)
	if err != nil {
		return nil, err
	}
	root := path.Base(importPath)
	tables := make([]*Table, len(catalog.Tables))
	packages := map[string]*Table{}
	for i, table := range catalog.Tables {
		tables[i] = &Table{table: table, root: root}
		if other, ok := packages[tables[i].Package()]; ok {
			return nil, fmt.Errorf("sqlitego: tables %s and %s are both package %s", other.Backticked(), tables[i].Backticked(), tables[i].Package())
		}
		packages[tables[i].Package()] = tables[i]
	}
	for _, table := range tables {
		table.Includes = includes(g.log, table, tables)
	}
	file := &File{
		Package: root,
		Import:  importPath,
		Tables:  tables,
	}
	templates.Add(&gotext.File{Path: "pogo.go", Template: "pogo.gotext", Data: file})
	templates.Add(&gotext.File{Path: "row.go", Template: "row.gotext", Data: file})
	for _, table := range tables {
		for _, column := range table.Columns() {
			if column.Fallback() {
				g.log.Warn("sqlitego: no Go type for column, using string", "table", table.table.Name, "column", column.Name(), "type", column.TypeName())
			}
		}
		templates.Add(&gotext.File{
			Path:     table.Path(),
			Template: "table.gotext",
			Data: &File{
				Package: table.Package(),
				Import:  importPath,
				Table:   table,
			},
		})
	}
	return templates.Generate()
}

// TODO: scaffold models like postgresgo
func (g *Generator) Scaffold(dir, clientDir, importPath string, catalog *pogo.Catalog) error {
	return errors.New("sqlitego: models not implemented yet")
}

// File is the template data for a generated Go file
type File struct {
	Package string
	Import  string   // import path of the root package
	Tables  []*Table // set for the root package
	Table   *Table   // set for table files
}

// Root is the name of the root package
func (f *File) Root() string {
	return path.Base(f.Import)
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

// RowImports are the imports used by the rows' fields
func (f *File) RowImports() []*imports.Import {
	set := imports.New()
	for _, table := range f.Tables {
		for _, column := range table.Columns() {
			if path := column.goType().importPath; path != "" {
				set.AddStd(path)
			}
		}
	}
	return set.List()
}

// Imports from the standard library used by the table file, which also
// imports the root package. Inputs of JSON columns take any value, and they
// don't have filters.
func (f *File) Imports() []*imports.Import {
	set := imports.New()
	set.AddStd("context")
	for _, column := range f.Table.Columns() {
		if path := column.goType().importPath; path != "" && !column.JSONInput() {
			set.AddStd(path)
		}
	}
	return set.List()
}
