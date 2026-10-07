package lint_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/matryer/is"
	"github.com/matthewmueller/logs"
	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/golang"
	"github.com/matthewmueller/pogo/internal/golden"
	"github.com/matthewmueller/pogo/internal/lint"
	"github.com/matthewmueller/pogo/postgres"
	"github.com/matthewmueller/pogo/types"
	"golang.org/x/tools/go/analysis/analysistest"
)

// catalog of the tables in testdata/pogo: orgs have members and projects, and
// projects have lanes, which may have a member as their manager. Projects are
// unique by their org and slug.
func catalog() *pogo.Catalog {
	table := func(name string, columns ...*pogo.Column) *pogo.Table {
		return &pogo.Table{Name: name, Columns: columns, PrimaryKey: &pogo.PrimaryKey{Columns: columns[:1]}}
	}
	id := func() *pogo.Column { return &pogo.Column{Name: "id", Type: &types.Int32{}} }
	orgs := table("orgs", id(), &pogo.Column{Name: "name", Type: &types.String{}})
	members := table("members", id(), &pogo.Column{Name: "org_id", Type: &types.Int32{}}, &pogo.Column{Name: "name", Type: &types.String{}})
	projects := table("projects", id(), &pogo.Column{Name: "org_id", Type: &types.Int32{}}, &pogo.Column{Name: "slug", Type: &types.String{}})
	lanes := table("lanes", id(), &pogo.Column{Name: "project_id", Type: &types.Int32{}}, &pogo.Column{Name: "manager_id", Type: &types.Int32{}, Nullable: true}, &pogo.Column{Name: "name", Type: &types.String{}})
	reference := func(table *pogo.Table, column string, target *pogo.Table) {
		for _, c := range table.Columns {
			if c.Name == column {
				table.ForeignKeys = append(table.ForeignKeys, &pogo.ForeignKey{
					Name:      table.Name + "_" + column + "_fkey",
					Columns:   []*pogo.Column{c},
					Reference: &pogo.ForeignReference{Table: target, Columns: target.Columns[:1]},
				})
			}
		}
	}
	reference(members, "org_id", orgs)
	reference(projects, "org_id", orgs)
	reference(lanes, "project_id", projects)
	reference(lanes, "manager_id", members)
	// projects can be upserted by their org and slug
	projects.UniqueConstraints = []*pogo.UniqueConstraint{{Name: "projects_org_id_slug_key", Columns: projects.Columns[1:3]}}
	return &pogo.Catalog{Tables: []*pogo.Table{lanes, members, orgs, projects}}
}

// testdata/pogo is generated, so the analyzer runs on the real shape
func TestFixture(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	is.NoErr(os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app/pogo\n"), 0644))
	is.NoErr(golang.New(logs.Default(), postgres.Dialect).Generate(dir, catalog()))
	is.NoErr(filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || path == filepath.Join(dir, "go.mod") {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		code, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return golden.Equal(string(code), filepath.Join("testdata", "pogo", rel))
	}))
}

func TestAnalyzer(t *testing.T) {
	analysistest.Run(t, "testdata", lint.Analyzer, "./app", "./model")
}
