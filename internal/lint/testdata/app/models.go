package app

import (
	"context"
	"fmt"

	"example.com/app/pogo"
	"example.com/app/pogo/org"
	"example.com/app/pogo/project"
)

// orgRow adds methods to the rows of the orgs table, like a scaffolded model
type orgRow struct {
	org.Org
}

// orgModel adds methods to the orgs table, like a scaffolded model
type orgModel struct {
	org.Model[orgRow]
}

func (m *orgModel) withMembers(ctx context.Context, db pogo.Tx) ([]*orgRow, error) { // want withMembers:`returns rows that include Members`
	return m.FindMany(ctx, db, m.Include().Members())
}

// model rows include what their model's methods did
func models() {
	orgs := &orgModel{}
	found, _ := orgs.FindMany(ctx, db, orgs.Include().Projects())
	fmt.Println(found[0].Projects)
	fmt.Println(found[0].Members) // want `pogo: Org.Members wasn't included, so it's nil: include it with org.Include\(\).Members\(\)`
	one, _ := orgs.FindByID(ctx, db, 1)
	fmt.Println(one.Projects) // want `Org.Projects wasn't included`
	members, _ := orgs.withMembers(ctx, db)
	fmt.Println(members[0].Members)
	fmt.Println(members[0].Projects) // want `Org.Projects wasn't included`
	// rows that are loaded by hand aren't reported
	loaded, _ := orgs.FindByID(ctx, db, 2)
	loaded.Projects = []*pogo.Project{}
	fmt.Println(loaded.Projects)
}

// projectModel adds methods to the projects table
type projectModel struct {
	project.Model[project.Project]
}

// model methods are checked like the functions of a table's package
func modelCalls() {
	projects := &projectModel{}
	projects.DeleteMany(ctx, db, projects.Where())                      // want `pogo: DeleteMany needs a filter with a condition, or use project.DeleteAll to delete every row`
	projects.UpdateByID(ctx, db, 1, projects.New())                     // want `pogo: UpdateByID doesn't change anything, because the input doesn't set a column`
	projects.UpsertByOrgIDAndSlug(ctx, db, projects.New().OrgID(1))     // want `pogo: UpsertByOrgIDAndSlug needs the input to set Slug`
	projects.FindMany(ctx, db, projects.Limit(10), projects.Offset(10)) // want `pogo: Offset without OrderBy skips arbitrary rows`
	projects.FindMany(ctx, db, projects.OrderBy().IDAsc(), projects.Offset(10))
	projects.UpsertByOrgIDAndSlug(ctx, db, projects.New().OrgID(1).Slug("api"))
}
