package golang

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/internal/gotext"
)

// scaffold a model package in dir for each table, which embeds the table's
// package of the client at the import path to add methods to its rows and
// queries. A model is then yours to change, and while it's connected, meaning
// its Model struct only embeds the Model of its table's package, it follows
// its table:
//
//   - When a table disappears and a new table shares at least 75% of its
//     columns, the table was renamed, so the model is moved and rewritten.
//   - When a table is dropped, the model is deleted while it's still the
//     scaffold. Once it has your code, it's kept.
//
// Models that aren't connected are left alone. It runs before generating the
// client in clientDir again, since its previous packages have the columns
// that renamed tables are matched by.
func (g *Generator) scaffold(dir, clientDir, importPath string, catalog *pogo.Catalog) error {
	scaffolds, err := g.scaffolds(importPath, catalog)
	if err != nil {
		return err
	}
	renamed, err := sync(g.log, dir, importPath, clientDir, scaffolds)
	if err != nil {
		return err
	}
	// the client is in the models' internal/pogo
	return group(g.log, dir, path.Dir(path.Dir(importPath)), scaffolds, renamed)
}

// scaffolds a model package for each table, which embeds the table's package
// of the client at the import path. Tables whose model would declare a name
// twice, or be an internal package, are skipped.
func (g *Generator) scaffolds(importPath string, catalog *pogo.Catalog) ([]*scaffold, error) {
	templates, err := gotext.Parse(fsys)
	if err != nil {
		return nil, err
	}
	target, err := newTarget(path.Base(importPath), g.dialect)
	if err != nil {
		return nil, err
	}
	var models []*scaffold
	for _, t := range catalog.Tables {
		table := &table{table: t, target: target}
		if pascal := table.Pascal(); pascal == "Model" || pascal == "New" || table.Package() == "internal" {
			g.log.Warn("golang: skipping model whose names collide", "table", table.table.Name, "package", table.Package())
			continue
		}
		templates.Add(&gotext.File{
			Path:     table.Path(),
			Template: "model.gotext",
			Data:     &file{Package: table.Package(), Import: importPath, Table: table},
		})
		columns := make([]string, len(table.table.Columns))
		for i, column := range table.table.Columns {
			columns[i] = column.Name
		}
		models = append(models, &scaffold{Table: table.table.Name, Columns: columns, Package: table.Package(), Row: table.Pascal(), Field: table.Plural()})
	}
	files, err := templates.Generate()
	if err != nil {
		return nil, err
	}
	for i, file := range files {
		models[i].File = file
	}
	return models, nil
}

// scaffold of a table's model package
type scaffold struct {
	Table   string     // name of the table
	Columns []string   // names of the table's columns, which renamed tables are matched by
	Package string     // name of the package, which is also its directory
	Row     string     // name of the row type that embeds the generated row (e.g. Task)
	Field   string     // name of the model's field in model.go (e.g. Tasks)
	File    *pogo.File // the scaffold, relative to the model directory (e.g. task/task.go)
}

// sync the model packages in dir with the scaffolds of the client at the
// import path, and return the models it renamed. It runs before the client in
// clientDir is generated again, since the previous packages of dropped tables
// have the columns that renamed tables are matched by.
func sync(log *slog.Logger, dir, client, clientDir string, models []*scaffold) (map[*previousTable]*scaffold, error) {
	current := map[string]bool{}
	var added []*scaffold
	for _, model := range models {
		current[model.Package] = true
		if _, err := os.Stat(filepath.Join(dir, model.Package)); errors.Is(err, fs.ErrNotExist) {
			added = append(added, model)
		} else if err != nil {
			return nil, err
		}
	}
	orphans, err := orphans(dir, client, clientDir, current)
	if err != nil {
		return nil, err
	}
	renamed, taken := map[*previousTable]*scaffold{}, map[*scaffold]bool{}
	for _, orphan := range orphans {
		if model := match(orphan, orphans, added); model != nil {
			renamed[orphan], taken[model] = model, true
		}
	}
	for _, orphan := range orphans {
		if model, ok := renamed[orphan]; ok {
			if err := rename(log, dir, client, orphan, model); err != nil {
				return nil, err
			}
			continue
		}
		files, err := parse(filepath.Join(dir, orphan.Package))
		if err != nil {
			return nil, err
		}
		if !untouched(files) {
			log.Warn("golang: keeping the model of a dropped table, because it has your code", "package", orphan.Package)
			continue
		}
		log.Info("golang: deleting the model of a dropped table", "package", orphan.Package)
		if err := os.RemoveAll(filepath.Join(dir, orphan.Package)); err != nil {
			return nil, err
		}
	}
	for _, model := range added {
		if taken[model] {
			continue
		}
		path := filepath.Join(dir, filepath.FromSlash(model.File.Path))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, model.File.Data, 0644); err != nil {
			return nil, err
		}
	}
	return renamed, nil
}

// previousTable of a model, as the client generated it before
type previousTable struct {
	Name    string   // e.g. tasks
	Package string   // e.g. task
	Row     string   // e.g. Task
	Columns []string // e.g. id, slug
}

// orphans are the connected models in dir whose tables aren't current, with
// their tables from the client's previous packages. A table without a previous
// package only has its package. The client and its aliases aren't models.
func orphans(dir, client, clientDir string, current map[string]bool) ([]*previousTable, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var orphans []*previousTable
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "internal" || entry.Name() == path.Base(client) || current[entry.Name()] {
			continue
		}
		ok, err := connected(filepath.Join(dir, entry.Name()), client, entry.Name())
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		orphan, err := previous(clientDir, entry.Name())
		if err != nil {
			return nil, err
		}
		orphans = append(orphans, orphan)
	}
	return orphans, nil
}

// previous table of the package, from the descriptor in its generated package
// (e.g. var table = &pogo.Table[Task, Task]{Name: `"tasks"`, Columns: ...})
func previous(clientDir, pkg string) (*previousTable, error) {
	t := &previousTable{Package: pkg}
	files, err := parse(filepath.Join(clientDir, pkg))
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		for _, decl := range file.ast.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.VAR {
				continue
			}
			for _, spec := range gen.Specs {
				spec := spec.(*ast.ValueSpec)
				if len(spec.Names) != 1 || spec.Names[0].Name != "table" || len(spec.Values) != 1 {
					continue
				}
				if unary, ok := spec.Values[0].(*ast.UnaryExpr); ok {
					if literal, ok := unary.X.(*ast.CompositeLit); ok {
						describe(t, literal)
					}
				}
			}
		}
	}
	return t, nil
}

// describe the table with the descriptor's row type, name and columns
func describe(t *previousTable, descriptor *ast.CompositeLit) {
	if index, ok := descriptor.Type.(*ast.IndexListExpr); ok {
		switch row := index.Indices[0].(type) {
		case *ast.Ident:
			t.Row = row.Name
		case *ast.SelectorExpr:
			t.Row = row.Sel.Name
		}
	}
	for _, elt := range descriptor.Elts {
		field, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := field.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "Name":
			t.Name = unquoteName(field.Value)
		case "Columns":
			if columns, ok := field.Value.(*ast.CompositeLit); ok {
				for _, column := range columns.Elts {
					t.Columns = append(t.Columns, unquoteName(column))
				}
			}
		}
	}
}

// unquoteName of a quoted identifier in a string literal (e.g. `"tasks"` is tasks)
func unquoteName(expr ast.Expr) string {
	literal, ok := expr.(*ast.BasicLit)
	if !ok {
		return ""
	}
	quoted, err := strconv.Unquote(literal.Value)
	if err != nil {
		return ""
	}
	name, err := strconv.Unquote(quoted)
	if err != nil {
		return ""
	}
	return name
}

// match returns the added model that the orphan's table was renamed to, which
// shares at least 75% of the columns of the larger of the two tables. Each
// side must have only one match, so similar tables are never mixed up.
func match(orphan *previousTable, orphans []*previousTable, added []*scaffold) *scaffold {
	var found *scaffold
	for _, model := range added {
		if !similar(orphan.Columns, model.Columns) {
			continue
		}
		if found != nil {
			return nil
		}
		found = model
	}
	if found == nil {
		return nil
	}
	for _, other := range orphans {
		if other != orphan && similar(other.Columns, found.Columns) {
			return nil
		}
	}
	return found
}

// similar is true if at least 75% of the columns of the larger table are in
// both
func similar(a, b []string) bool {
	shared := 0
	for _, column := range a {
		if slices.Contains(b, column) {
			shared++
		}
	}
	return shared > 0 && shared*4 >= max(len(a), len(b))*3
}

// untouched is true if the package is still the scaffold: one file with New,
// the row type and the Model, which each only embed their generated type
func untouched(files []*goFile) bool {
	if len(files) != 1 {
		return false
	}
	for _, decl := range files[0].ast.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if decl.Recv != nil || decl.Name.Name != "New" {
				return false
			}
		case *ast.GenDecl:
			if decl.Tok == token.IMPORT {
				continue
			}
			if decl.Tok != token.TYPE {
				return false
			}
			for _, spec := range decl.Specs {
				fields, ok := spec.(*ast.TypeSpec).Type.(*ast.StructType)
				if !ok || len(fields.Fields.List) != 1 || fields.Fields.List[0].Names != nil {
					return false
				}
			}
		}
	}
	return true
}

// connected is true if the package in dir has a Model struct whose only field
// embeds the Model of the client's package with the same name
func connected(dir, client, pkg string) (bool, error) {
	files, err := parse(dir)
	if err != nil {
		return false, err
	}
	for _, file := range files {
		name, ok := imported(file.ast, client+"/"+pkg)
		if !ok {
			continue
		}
		for _, decl := range file.ast.Decls {
			if gen, ok := decl.(*ast.GenDecl); ok && gen.Tok == token.TYPE {
				for _, spec := range gen.Specs {
					if spec := spec.(*ast.TypeSpec); spec.Name.Name == "Model" && embedsModel(spec.Type, name) {
						return true, nil
					}
				}
			}
		}
	}
	return false, nil
}

// embedsModel is true if the type is a struct whose only field embeds the
// Model of the package with the name (e.g. struct{ task.Model[Task] })
func embedsModel(t ast.Expr, name string) bool {
	fields, ok := t.(*ast.StructType)
	if !ok || len(fields.Fields.List) != 1 || fields.Fields.List[0].Names != nil {
		return false
	}
	index, ok := fields.Fields.List[0].Type.(*ast.IndexExpr)
	if !ok {
		return false
	}
	selector, ok := index.X.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Model" {
		return false
	}
	x, ok := selector.X.(*ast.Ident)
	return ok && x.Name == name
}

// imported returns the name that the file imports the path by
func imported(file *ast.File, importPath string) (string, bool) {
	for _, spec := range file.Imports {
		if value, err := strconv.Unquote(spec.Path.Value); err != nil || value != importPath {
			continue
		}
		if spec.Name != nil {
			return spec.Name.Name, true
		}
		return path.Base(importPath), true
	}
	return "", false
}

// rename the connected model of a renamed table to the model's package. The
// package's files are rewritten for the new package, its import of the
// client's package and its row type. Code that imports the model elsewhere
// isn't changed, so it stops compiling where it needs updating.
func rename(log *slog.Logger, dir, client string, old *previousTable, model *scaffold) error {
	from, to := filepath.Join(dir, old.Package), filepath.Join(dir, model.Package)
	files, err := parse(from)
	if err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		return err
	}
	for _, file := range files {
		path := filepath.Join(to, filepath.Base(file.path))
		// the scaffolded file is named for its package
		if filepath.Base(file.path) == old.Package+".go" {
			if err := os.Rename(path, filepath.Join(to, model.Package+".go")); err != nil {
				return err
			}
			path = filepath.Join(to, model.Package+".go")
		}
		rewrite(file.ast, client, old, model)
		code := new(bytes.Buffer)
		if err := format.Node(code, file.fset, file.ast); err != nil {
			return err
		}
		if err := os.WriteFile(path, code.Bytes(), 0644); err != nil {
			return err
		}
	}
	log.Info("golang: renamed the model of a renamed table", "from", old.Package, "to", model.Package)
	return nil
}

// rewrite the file for the model's package, the client's package it imports
// and its row type. Identifiers named like the row are renamed, except for
// selectors of other imports. Comments that start with the package or the row
// are renamed too, along with the table's name in backticks.
func rewrite(file *ast.File, client string, old *previousTable, model *scaffold) {
	starts := strings.NewReplacer("// Package "+old.Package+" ", "// Package "+model.Package+" ", "// "+old.Row+" ", "// "+model.Row+" ")
	for _, group := range file.Comments {
		for _, comment := range group.List {
			comment.Text = strings.ReplaceAll(starts.Replace(comment.Text), "`"+old.Name+"`", "`"+model.Table+"`")
		}
	}
	switch file.Name.Name {
	case old.Package:
		file.Name.Name = model.Package
	case old.Package + "_test":
		file.Name.Name = model.Package + "_test"
	}
	renames := map[string]string{old.Row: model.Row}
	// imports of other packages, whose selectors aren't the row
	others := map[string]bool{}
	for _, spec := range file.Imports {
		value, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		if value != client+"/"+old.Package {
			if spec.Name != nil {
				others[spec.Name.Name] = true
			} else {
				others[path.Base(value)] = true
			}
			continue
		}
		spec.Path.Value = strconv.Quote(client + "/" + model.Package)
		if spec.Name == nil {
			renames[old.Package] = model.Package
		}
	}
	skip := map[*ast.Ident]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		if selector, ok := node.(*ast.SelectorExpr); ok {
			if x, ok := selector.X.(*ast.Ident); ok && others[x.Name] {
				skip[selector.Sel] = true
			}
		}
		return true
	})
	ast.Inspect(file, func(node ast.Node) bool {
		if ident, ok := node.(*ast.Ident); ok && !skip[ident] && ident != file.Name {
			if name, ok := renames[ident.Name]; ok {
				ident.Name = name
			}
		}
		return true
	})
}

// goFile of a package, parsed with its comments
type goFile struct {
	path string
	fset *token.FileSet
	ast  *ast.File
}

// parse the Go files in dir
func parse(dir string) ([]*goFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var files []*goFile
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".go" {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("golang: unable to parse %s: %w", path, err)
		}
		files = append(files, &goFile{path, fset, parsed})
	}
	return files, nil
}
