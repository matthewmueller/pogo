package golang

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"go/token"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/internal/gotext"
	"golang.org/x/mod/modfile"
)

//go:embed *.gotext
var fsys embed.FS

// New generator of Go clients for the database's dialect of SQL
func New(log *slog.Logger, dialect *pogo.Dialect) *Generator {
	return &Generator{log: log, dialect: dialect}
}

type Generator struct {
	log     *slog.Logger
	dialect *pogo.Dialect

	// Models scaffolds a model package in the directory for each table, with
	// the client in its internal/pogo, so only the models can import it. The
	// models' package has the client's Tx, IsNotFound and enums in pogo.go, for
	// code outside of the models.
	Models bool
}

var _ pogo.Generator = (*Generator)(nil)

// Generate the client in dir from the catalog, removing the files it generated
// before that it doesn't anymore. The client's import path comes from the
// nearest go.mod. With Models, the client is generated in dir/internal/pogo,
// a model is scaffolded in dir for each table and the aliases of the client
// that code outside of the models uses are generated in dir/pogo.go.
func (g *Generator) Generate(dir string, catalog *pogo.Catalog) error {
	clientDir := dir
	if g.Models {
		clientDir = filepath.Join(dir, "internal", "pogo")
	}
	importPath, err := importPath(clientDir)
	if err != nil {
		return err
	}
	files, err := g.generate(importPath, catalog)
	if err != nil {
		return err
	}
	// scaffold while the client still has the previous packages, whose columns
	// match dropped tables with the new tables they were renamed to
	if g.Models {
		if err := g.scaffold(dir, clientDir, importPath, catalog); err != nil {
			return err
		}
		if err := g.alias(dir, importPath, catalog); err != nil {
			return err
		}
	}
	for _, file := range files {
		if err := writeFile(clientDir, file); err != nil {
			return err
		}
	}
	return removeStale(clientDir, files)
}

// writeFile writes the file under dir, unless it's already there unchanged,
// so file watchers don't rebuild what didn't change
func writeFile(dir string, file *pogo.File) error {
	path := filepath.Join(dir, filepath.FromSlash(file.Path))
	if data, err := os.ReadFile(path); err == nil && bytes.Equal(data, file.Data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, file.Data, 0644)
}

// render the file at the path from a single template
func render(path, template string, data any) ([]byte, error) {
	templates, err := gotext.Parse(fsys)
	if err != nil {
		return nil, err
	}
	templates.Add(&gotext.File{Path: path, Template: template, Data: data})
	files, err := templates.Generate()
	if err != nil {
		return nil, err
	}
	return files[0].Data, nil
}

// modelImport is the import path of the models, whose internal/pogo has the
// client at the import path
func modelImport(importPath string) string {
	return path.Dir(path.Dir(importPath))
}

// collides is true for names that model.go and pogo.go already declare
func collides(pascal string) bool {
	return pascal == "Model" || pascal == "New"
}

// generate the root package at the import path, which has the rows, enums and
// runtime, and a package for each table in its directory
func (g *Generator) generate(importPath string, catalog *pogo.Catalog) ([]*pogo.File, error) {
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
		Locks:   g.dialect.Locks,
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

// alias generates pogo.go in the models' package in dir, with what code
// outside of the models needs from the client at the import path, which only
// they can import: its Tx, IsNotFound and enums. Enums named like the Model
// and New of model.go are skipped.
func (g *Generator) alias(dir, importPath string, catalog *pogo.Catalog) error {
	pkg := path.Base(modelImport(importPath))
	if !token.IsIdentifier(pkg) {
		g.log.Warn("golang: skipping pogo.go, because the models' import path doesn't end in a package name", "package", pkg)
		return nil
	}
	var enums []*enum
	for _, e := range catalog.Enums {
		enum := &enum{e}
		if collides(enum.Pascal()) {
			g.log.Warn("golang: skipping the alias of an enum whose name collides", "enum", e.Name)
			continue
		}
		enums = append(enums, enum)
	}
	code, err := render("pogo.go", "alias.gotext", &file{Package: pkg, Import: importPath, Enums: enums})
	if err != nil {
		return err
	}
	if err := writeFile(dir, &pogo.File{Path: "pogo.go", Data: code}); err != nil {
		return err
	}
	// the aliases had their own package before
	old := filepath.Join(dir, "pogo")
	if _, err := os.Stat(old); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if err := removeStale(old, nil); err != nil {
		return err
	}
	if entries, err := os.ReadDir(old); err != nil || len(entries) > 0 {
		return err
	}
	return os.Remove(old)
}

// file is the template data for a generated Go file
type file struct {
	Package string
	Import  string   // import path of the root package
	Enums   []*enum  // set for the root package
	Tables  []*table // set for the root package
	Table   *table   // set for table files
	Locks   bool     // rows can be locked, which the root package's runtime checks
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

// RowImports are the standard library paths used by the rows' fields
func (f *file) RowImports() []string {
	set := map[string]bool{}
	for _, table := range f.Tables {
		for _, column := range table.Columns() {
			if path := column.goType().importPath; path != "" {
				set[path] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(set))
}

// Imports from the standard library used by the table file, which also
// imports the root package. Inputs of JSON columns take any value, so they
// only use their type to compare nullable ones with NULL.
func (f *file) Imports() []string {
	set := map[string]bool{"context": true}
	for _, column := range f.Table.Columns() {
		path := column.goType().importPath
		if path == "" || column.JSONInput() && (!column.Nullable() || len(column.Wheres()) == 0) {
			continue
		}
		set[path] = true
	}
	return slices.Sorted(maps.Keys(set))
}

// importPath of the directory, from the module path in the nearest go.mod.
// The generated packages import each other by it.
func importPath(dir string) (string, error) {
	for mod := dir; ; mod = filepath.Dir(mod) {
		data, err := os.ReadFile(filepath.Join(mod, "go.mod"))
		if errors.Is(err, fs.ErrNotExist) {
			if filepath.Dir(mod) == mod {
				return "", fmt.Errorf("golang: unable to find a go.mod in %s or above it, which the generated packages need to import each other", dir)
			}
			continue
		} else if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(mod, dir)
		if err != nil {
			return "", err
		}
		return path.Join(modfile.ModulePath(data), filepath.ToSlash(rel)), nil
	}
}

// header starts every file that pogo generates
const header = "// Code generated by pogo. DO NOT EDIT."

// removeStale removes files that pogo generated before but not this time, like
// the package of a dropped table, along with the directories they leave
// empty. Files that pogo didn't generate are kept.
func removeStale(outDir string, files []*pogo.File) error {
	generated := make(map[string]bool, len(files))
	for _, file := range files {
		generated[filepath.Join(outDir, filepath.FromSlash(file.Path))] = true
	}
	var removed []string
	err := filepath.WalkDir(outDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || generated[path] || filepath.Ext(path) != ".go" {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.HasPrefix(data, []byte(header)) {
			return nil
		}
		removed = append(removed, path)
		return os.Remove(path)
	})
	if err != nil {
		return err
	}
	for _, path := range removed {
		dir := filepath.Dir(path)
		entries, err := os.ReadDir(dir)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return err
		}
		if len(entries) == 0 && dir != outDir {
			if err := os.Remove(dir); err != nil {
				return err
			}
		}
	}
	return nil
}
