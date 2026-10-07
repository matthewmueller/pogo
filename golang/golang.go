package golang

import (
	"embed"
	"fmt"
	"log/slog"
	"path"
	"slices"
	"strings"

	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/internal/gotext"
	"github.com/matthewmueller/pogo/internal/imports"
)

//go:embed *.gotext
var fsys embed.FS

// New generator of Go clients for the database's dialect of SQL
func New(log *slog.Logger, dialect *pogo.Dialect) *Generator {
	return &Generator{log, dialect}
}

type Generator struct {
	log     *slog.Logger
	dialect *pogo.Dialect
}

var _ pogo.Generator = (*Generator)(nil)

// Generate the root package at the import path, which has the rows, enums and
// runtime, and a package for each table in its directory
func (g *Generator) Generate(importPath string, catalog *pogo.Catalog) ([]*pogo.File, error) {
	templates, err := gotext.Parse(fsys)
	if err != nil {
		return nil, err
	}
	root := path.Base(importPath)
	target, err := newTarget(root, g.dialect)
	if err != nil {
		return nil, err
	}
	enums := make([]*enum, len(catalog.Enums))
	for i, e := range catalog.Enums {
		enums[i] = &enum{e}
	}
	tables := make([]*table, len(catalog.Tables))
	packages := map[string]*table{}
	for i, t := range catalog.Tables {
		tables[i] = &table{table: t, target: target}
		if other, ok := packages[tables[i].Package()]; ok {
			return nil, fmt.Errorf("golang: tables %s and %s are both package %s", other.Backticked(), tables[i].Backticked(), tables[i].Package())
		}
		packages[tables[i].Package()] = tables[i]
	}
	for _, table := range tables {
		table.Includes = includes(g.log, table, tables)
	}
	data := &file{
		Package: root,
		Import:  importPath,
		Enums:   enums,
		Tables:  tables,
	}
	templates.Add(&gotext.File{Path: "pogo.go", Template: "pogo.gotext", Data: data})
	templates.Add(&gotext.File{Path: strings.TrimSuffix(target.driver.runtime, "text"), Template: target.driver.runtime, Data: data})
	if len(enums) > 0 {
		templates.Add(&gotext.File{Path: "enum.go", Template: "enum.gotext", Data: data})
	}
	templates.Add(&gotext.File{Path: "row.go", Template: "row.gotext", Data: data})
	for _, table := range tables {
		for _, column := range table.Columns() {
			if column.Fallback() {
				g.log.Warn("golang: no Go type for column, using string", "table", table.table.Name, "column", column.Name(), "type", column.TypeName())
			}
		}
		templates.Add(&gotext.File{
			Path:     table.Path(),
			Template: "table.gotext",
			Data: &file{
				Package: table.Package(),
				Import:  importPath,
				Table:   table,
			},
		})
	}
	return templates.Generate()
}

// file is the template data for a generated Go file
type file struct {
	Package string
	Import  string   // import path of the root package
	Enums   []*enum  // set for the root package
	Tables  []*table // set for the root package
	Table   *table   // set for table files
}

// Root is the name of the root package
func (f *file) Root() string {
	return path.Base(f.Import)
}

// Example is the table that the package docs use as an example, which is the
// first one with includes, or else the first one. It's nil without tables.
func (f *file) Example() *table {
	if i := slices.IndexFunc(f.Tables, func(table *table) bool { return len(table.Includes) > 0 }); i >= 0 {
		return f.Tables[i]
	}
	if len(f.Tables) > 0 {
		return f.Tables[0]
	}
	return nil
}

// RowImports are the imports used by the rows' fields
func (f *file) RowImports() []*imports.Import {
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
// imports the root package. Inputs of JSON columns take any value, so they
// only use their type to compare nullable ones with NULL.
func (f *file) Imports() []*imports.Import {
	set := imports.New()
	set.AddStd("context")
	for _, column := range f.Table.Columns() {
		path := column.goType().importPath
		if path == "" || column.InputType() == "any" && (!column.Nullable() || len(column.Wheres()) == 0) {
			continue
		}
		set.AddStd(path)
	}
	return set.List()
}
