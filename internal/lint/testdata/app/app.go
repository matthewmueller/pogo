package app

import (
	"context"
	"fmt"

	"example.com/app/model"
	"example.com/app/pogo"
)

var ctx = context.Background()

var db pogo.DB

func direct() {
	orgs, _ := pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Projects())
	fmt.Println(orgs[0].Projects)
	fmt.Println(orgs[0].Members) // want `pogo: Org.Members wasn't included, so it's nil: include it with pogo.Orgs.Include\(\).Members\(\)`
}

func find() {
	org, _ := pogo.Orgs.Find(ctx, db, pogo.Orgs.Where().Name("acme"))
	fmt.Println(org.Projects) // want `Org.Projects wasn't included`
	org, _ = pogo.Orgs.FindByID(ctx, db, 1, pogo.Orgs.Include().Projects().Members())
	fmt.Println(org.Projects, org.Members)
}

func loop() {
	orgs, _ := pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Order().IDAsc(), pogo.Orgs.Include().Members())
	for _, org := range orgs {
		fmt.Println(org.Members)
		fmt.Println(org.Projects) // want `Org.Projects wasn't included`
	}
	for i := range orgs {
		fmt.Println(orgs[i].Projects) // want `Org.Projects wasn't included`
	}
	for _, org := range orgs[1:] {
		fmt.Println(org.Projects) // want `Org.Projects wasn't included`
	}
}

// rows that are created, updated or deleted include nothing
func create() {
	org, _ := pogo.Orgs.Create(ctx, db, pogo.Orgs.New().Name("acme"))
	fmt.Println(org.Projects) // want `Org.Projects wasn't included`
}

func branches(both bool) {
	orgs, _ := pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Members().Projects())
	if !both {
		orgs, _ = pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Members())
	}
	fmt.Println(orgs[0].Members)
	fmt.Println(orgs[0].Projects) // want `Org.Projects wasn't included`
}

func nested() {
	orgs, _ := pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Projects(
		pogo.Projects.Where().Slug("api"),
		pogo.Projects.Include().Lanes(pogo.Lanes.Include().Manager()),
	))
	for _, project := range orgs[0].Projects {
		fmt.Println(project.Org) // want `Project.Org wasn't included, so it's nil: include it with pogo.Projects.Include\(\).Org\(\)`
		for _, lane := range project.Lanes {
			fmt.Println(lane.Manager)
			fmt.Println(lane.Project) // want `Lane.Project wasn't included`
		}
	}
}

// conditions that aren't known when checking are never reported
func dynamic(includeProjects bool, conds ...pogo.OrgsCondition) {
	orgs, _ := pogo.Orgs.FindMany(ctx, db, conds...)
	fmt.Println(orgs[0].Projects)
	include := pogo.Orgs.Include()
	if includeProjects {
		include.Projects()
	}
	orgs, _ = pogo.Orgs.FindMany(ctx, db, include)
	fmt.Println(orgs[0].Projects)
	var cond pogo.OrgsCondition = pogo.Orgs.Include().Projects()
	orgs, _ = pogo.Orgs.FindMany(ctx, db, cond)
	fmt.Println(orgs[0].Projects)
}

// rows that are loaded some other way are never reported
func loaded() {
	orgs, _ := pogo.Orgs.FindMany(ctx, db)
	load(orgs)
	fmt.Println(orgs[0].Projects)
	org, _ := pogo.Orgs.FindByID(ctx, db, 1)
	org.Projects = []*pogo.Project{}
	fmt.Println(org.Projects)
}

func load(orgs []*pogo.Org) {
	for _, org := range orgs {
		org.Projects = []*pogo.Project{}
	}
	// rows from parameters aren't known
	fmt.Println(orgs[0].Members)
}

// helpers in the same package
func orgs() ([]*pogo.Org, error) { // want orgs:`returns rows that include Members`
	return pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Members())
}

func helper() {
	orgs, _ := orgs()
	fmt.Println(orgs[0].Members)
	fmt.Println(orgs[0].Projects) // want `Org.Projects wasn't included`
}

// models in another package, like a controller in MVC
func controller() {
	orgs, _ := model.Orgs(ctx, db)
	for _, project := range orgs[0].Projects {
		for _, lane := range project.Lanes {
			fmt.Println(lane.Manager)
		}
	}
	fmt.Println(orgs[0].Members) // want `Org.Members wasn't included`
	org, _ := model.Org(ctx, db, 1)
	fmt.Println(org.Projects) // want `Org.Projects wasn't included`
	either, _ := model.Either(ctx, db, true)
	fmt.Println(either[0].Members)
	fmt.Println(either[0].Projects) // want `Org.Projects wasn't included`
	found, _ := model.Find(ctx, db)
	fmt.Println(found[0].Projects)
}

// errors are usually checked
func checked() error {
	orgs, err := pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Projects())
	if err != nil {
		return fmt.Errorf("app: unable to find orgs: %w", err)
	}
	fmt.Println(orgs[0].Members) // want `Org.Members wasn't included`
	return nil
}

// errors are often passed to a function, which doesn't change the rows
func must() {
	orgs, err := pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Projects())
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
	orgs, _ := pogo.Orgs.FindMany(ctx, db)
	fmt.Println(orgs[0].Projects) //pogo:ignore asserting it's nil
	//pogo:ignore
	fmt.Println(orgs[0].Members)
	fmt.Println(orgs[0].Members)  // want `Org.Members wasn't included`
	fmt.Println(orgs[0].Projects) //pogo:ignored isn't the directive // want `Org.Projects wasn't included`
}

// nested rows loaded by hand through one org.Projects aren't known through another
func nestedLoaded() {
	orgs, _ := pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Projects())
	for _, project := range orgs[0].Projects {
		project.Lanes = []*pogo.Lane{}
	}
	fmt.Println(orgs[0].Projects[0].Lanes)
	// but what the orgs include is still known
	fmt.Println(orgs[0].Members) // want `Org.Members wasn't included`
}

// included rows are shared, so loading one lane's project loads the other's
func sharedLoaded() {
	lanes, _ := pogo.Lanes.FindMany(ctx, db, pogo.Lanes.Include().Project())
	loadOrg(lanes[0].Project)
	fmt.Println(lanes[1].Project.Org)
	fmt.Println(lanes[1].Manager) // want `Lane.Manager wasn't included`
}

func loadOrg(project *pogo.Project) { project.Org = &pogo.Org{} }

// passing included rows to a function, like rendering them, keeps the rest known
func rendered() {
	orgs, _ := pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Projects())
	for _, org := range orgs {
		render(org.Projects)
	}
	fmt.Println(orgs[0].Members) // want `Org.Members wasn't included`
}

func render(projects []*pogo.Project) {}
