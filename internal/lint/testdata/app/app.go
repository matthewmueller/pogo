package app

import (
	"context"
	"fmt"

	"example.com/app/model"
	"example.com/app/pogo"
	"example.com/app/pogo/lane"
	"example.com/app/pogo/org"
	"example.com/app/pogo/project"
)

var ctx = context.Background()

var db pogo.Tx

func direct() {
	orgs, _ := org.FindMany(ctx, db, org.Include().Projects())
	fmt.Println(orgs[0].Projects)
	fmt.Println(orgs[0].Members) // want `pogo: Org.Members wasn't included, so it's nil: include it with org.Include\(\).Members\(\)`
}

func find() {
	row, _ := org.Find(ctx, db, org.Where().Name("acme"))
	fmt.Println(row.Projects) // want `Org.Projects wasn't included`
	row, _ = org.FindByID(ctx, db, 1, org.Include().Projects().Members())
	fmt.Println(row.Projects, row.Members)
}

func loop() {
	orgs, _ := org.FindMany(ctx, db, org.OrderBy().IDAsc(), org.Include().Members())
	for _, row := range orgs {
		fmt.Println(row.Members)
		fmt.Println(row.Projects) // want `Org.Projects wasn't included`
	}
	for i := range orgs {
		fmt.Println(orgs[i].Projects) // want `Org.Projects wasn't included`
	}
	for _, row := range orgs[1:] {
		fmt.Println(row.Projects) // want `Org.Projects wasn't included`
	}
}

// rows that are created, updated or deleted include nothing
func create() {
	row, _ := org.Create(ctx, db, org.New().Name("acme"))
	fmt.Println(row.Projects) // want `Org.Projects wasn't included`
}

func branches(both bool) {
	orgs, _ := org.FindMany(ctx, db, org.Include().Members().Projects())
	if !both {
		orgs, _ = org.FindMany(ctx, db, org.Include().Members())
	}
	fmt.Println(orgs[0].Members)
	fmt.Println(orgs[0].Projects) // want `Org.Projects wasn't included`
}

func nested() {
	orgs, _ := org.FindMany(ctx, db, org.Include().Projects(
		project.Where().Slug("api"),
		project.Include().Lanes(lane.Include().Manager()),
	))
	for _, projectRow := range orgs[0].Projects {
		fmt.Println(projectRow.Org) // want `Project.Org wasn't included, so it's nil: include it with project.Include\(\).Org\(\)`
		for _, laneRow := range projectRow.Lanes {
			fmt.Println(laneRow.Manager)
			fmt.Println(laneRow.Project) // want `Lane.Project wasn't included`
		}
	}
}

// the member package isn't imported, but it's named for the row
func unimported() {
	lanes, _ := lane.FindMany(ctx, db, lane.Include().Manager())
	fmt.Println(lanes[0].Manager.Org) // want `Member.Org wasn't included, so it's nil: include it with member.Include\(\).Org\(\)`
}

// conditions that aren't known when checking are never reported
func dynamic(includeProjects bool, conds ...org.Condition) {
	orgs, _ := org.FindMany(ctx, db, conds...)
	fmt.Println(orgs[0].Projects)
	include := org.Include()
	if includeProjects {
		include.Projects()
	}
	orgs, _ = org.FindMany(ctx, db, include)
	fmt.Println(orgs[0].Projects)
	var cond org.Condition = org.Include().Projects()
	orgs, _ = org.FindMany(ctx, db, cond)
	fmt.Println(orgs[0].Projects)
}

// rows that are loaded some other way are never reported
func loaded() {
	orgs, _ := org.FindMany(ctx, db)
	load(orgs)
	fmt.Println(orgs[0].Projects)
	row, _ := org.FindByID(ctx, db, 1)
	row.Projects = []*pogo.Project{}
	fmt.Println(row.Projects)
}

func load(orgs []*pogo.Org) {
	for _, row := range orgs {
		row.Projects = []*pogo.Project{}
	}
	// rows from parameters aren't known
	fmt.Println(orgs[0].Members)
}

// helpers in the same package
func orgs() ([]*pogo.Org, error) { // want orgs:`returns rows that include Members`
	return org.FindMany(ctx, db, org.Include().Members())
}

func helper() {
	orgs, _ := orgs()
	fmt.Println(orgs[0].Members)
	fmt.Println(orgs[0].Projects) // want `Org.Projects wasn't included`
}

// models in another package, like a controller in MVC
func controller() {
	orgs, _ := model.Orgs(ctx, db)
	for _, projectRow := range orgs[0].Projects {
		for _, laneRow := range projectRow.Lanes {
			fmt.Println(laneRow.Manager)
		}
	}
	fmt.Println(orgs[0].Members) // want `Org.Members wasn't included`
	orgRow, _ := model.Org(ctx, db, 1)
	fmt.Println(orgRow.Projects) // want `Org.Projects wasn't included`
	either, _ := model.Either(ctx, db, true)
	fmt.Println(either[0].Members)
	fmt.Println(either[0].Projects) // want `Org.Projects wasn't included`
	found, _ := model.Find(ctx, db)
	fmt.Println(found[0].Projects)
}

// errors are usually checked
func checked() error {
	orgs, err := org.FindMany(ctx, db, org.Include().Projects())
	if err != nil {
		return fmt.Errorf("app: unable to find orgs: %w", err)
	}
	fmt.Println(orgs[0].Members) // want `Org.Members wasn't included`
	return nil
}

// errors are often passed to a function, which doesn't change the rows
func must() {
	orgs, err := org.FindMany(ctx, db, org.Include().Projects())
	check(err)
	fmt.Println(orgs[0].Members) // want `Org.Members wasn't included`
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}

// //pogo:ignore ignores its own line or the line after
func ignored() {
	orgs, _ := org.FindMany(ctx, db)
	fmt.Println(orgs[0].Projects) //pogo:ignore asserting it's nil
	//pogo:ignore
	fmt.Println(orgs[0].Members)
	fmt.Println(orgs[0].Members)  // want `Org.Members wasn't included`
	fmt.Println(orgs[0].Projects) //pogo:ignored isn't the directive // want `Org.Projects wasn't included`
}

// nested rows loaded by hand through one org.Projects aren't known through another
func nestedLoaded() {
	orgs, _ := org.FindMany(ctx, db, org.Include().Projects())
	for _, row := range orgs[0].Projects {
		row.Lanes = []*pogo.Lane{}
	}
	fmt.Println(orgs[0].Projects[0].Lanes)
	// but what the orgs include is still known
	fmt.Println(orgs[0].Members) // want `Org.Members wasn't included`
}

// included rows are shared, so loading one lane's project loads the other's
func sharedLoaded() {
	lanes, _ := lane.FindMany(ctx, db, lane.Include().Project())
	loadOrg(lanes[0].Project)
	fmt.Println(lanes[1].Project.Org)
	fmt.Println(lanes[1].Manager) // want `Lane.Manager wasn't included`
}

func loadOrg(row *pogo.Project) { row.Org = &pogo.Org{} }

// passing included rows to a function, like rendering them, keeps the rest known
func rendered() {
	orgs, _ := org.FindMany(ctx, db, org.Include().Projects())
	for _, row := range orgs {
		render(row.Projects)
	}
	fmt.Println(orgs[0].Members) // want `Org.Members wasn't included`
}

func render(projects []*pogo.Project) {}
