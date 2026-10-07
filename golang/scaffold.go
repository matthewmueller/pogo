package golang

import (
	"path"

	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/internal/gotext"
	"github.com/matthewmueller/pogo/internal/scaffoldgo"
)

// Scaffold a model package in dir for each table, which embeds the table's
// package of the client at the import path to add methods to its rows and
// queries. Models are then yours to change, and connected models follow
// their table when it's renamed or dropped (see scaffoldgo). Scaffold before
// generating the client in clientDir again, since its previous packages have
// the columns that renamed tables are matched by.
func (g *Generator) Scaffold(dir, clientDir, importPath string, catalog *pogo.Catalog) error {
	scaffolds, err := g.scaffolds(importPath, catalog)
	if err != nil {
		return err
	}
	return scaffoldgo.Sync(g.log, dir, importPath, clientDir, scaffolds)
}

// scaffolds a model package for each table, which embeds the table's package
// of the client at the import path. Tables whose model would declare a name
// twice, or be an internal package, are skipped.
func (g *Generator) scaffolds(importPath string, catalog *pogo.Catalog) ([]*scaffoldgo.Model, error) {
	templates, err := gotext.Parse(fsys)
	if err != nil {
		return nil, err
	}
	var models []*scaffoldgo.Model
	for _, table := range catalog.Tables {
		table := &Table{table: table, root: path.Base(importPath), dialect: g.dialect}
		if pascal := table.Pascal(); pascal == "Model" || pascal == "New" || table.Package() == "internal" {
			g.log.Warn("golang: skipping model whose names collide", "table", table.table.Name, "package", table.Package())
			continue
		}
		templates.Add(&gotext.File{
			Path:     table.Path(),
			Template: "model.gotext",
			Data:     &File{Package: table.Package(), Import: importPath, Table: table},
		})
		columns := make([]string, len(table.table.Columns))
		for i, column := range table.table.Columns {
			columns[i] = column.Name
		}
		models = append(models, &scaffoldgo.Model{Table: table.table.Name, Columns: columns, Package: table.Package(), Row: table.Pascal()})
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
