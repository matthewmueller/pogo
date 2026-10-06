package app

import "example.com/app/pogo"

// updates and deletes need a filter with a condition
func filters(slug string) {
	pogo.Projects.DeleteMany(ctx, db, pogo.Projects.Where())                                  // want `pogo: DeleteMany needs a filter with a condition, or use pogo.Projects.DeleteAll to delete every row`
	pogo.Projects.DeleteMany(ctx, db, nil)                                                    // want `DeleteMany needs a filter with a condition`
	pogo.Projects.UpdateMany(ctx, db, pogo.Projects.New().Slug("api"), pogo.Projects.Where()) // want `pogo: UpdateMany needs a filter with a condition, or use pogo.Projects.UpdateAll to update every row`
	pogo.Projects.DeleteMany(ctx, db, pogo.Projects.Where().Slug(slug))
	// filters by related rows are conditions too
	pogo.Projects.DeleteMany(ctx, db, pogo.Projects.Where().Lanes(pogo.Lanes.Where()))
	// filters built across statements aren't known
	where := pogo.Projects.Where()
	if slug != "" {
		where.Slug(slug)
	}
	pogo.Projects.DeleteMany(ctx, db, where)
	pogo.Projects.DeleteAll(ctx, db)
}

// upserts need the input to set the key they upsert by
func upserts() {
	pogo.Projects.UpsertByOrgIDAndSlug(ctx, db, pogo.Projects.New().OrgID(1)) // want `pogo: UpsertByOrgIDAndSlug needs the input to set Slug`
	pogo.Projects.UpsertByOrgIDAndSlug(ctx, db, pogo.Projects.New().Slug("api").OrgID(1))
	pogo.Projects.UpsertByID(ctx, db, pogo.Projects.New().Slug("api")) // want `pogo: UpsertByID needs the input to set ID`
	pogo.Projects.UpsertManyByOrgIDAndSlug(ctx, db,
		pogo.Projects.New().OrgID(1).Slug("api"),
		pogo.Projects.New(), // want `pogo: UpsertManyByOrgIDAndSlug needs the input to set OrgID and Slug`
	)
	// only the created row needs the key
	pogo.Projects.UpsertWithByOrgIDAndSlug(ctx, db, pogo.Projects.New().OrgID(1).Slug("api"), pogo.Projects.New())
	pogo.Projects.UpsertWithByOrgIDAndSlug(ctx, db, pogo.Projects.New().OrgID(1), pogo.Projects.New().Slug("api")) // want `UpsertWithByOrgIDAndSlug needs the input to set Slug`
	pogo.Projects.FindOrCreateByOrgIDAndSlug(ctx, db, pogo.Projects.New().Slug("api"))                             // want `FindOrCreateByOrgIDAndSlug needs the input to set OrgID`
	// inputs built across statements aren't known
	input := pogo.Projects.New().OrgID(1)
	input.Slug("api")
	pogo.Projects.UpsertByOrgIDAndSlug(ctx, db, input)
}

// updates need the input to set a column
func updates() {
	pogo.Projects.UpdateByID(ctx, db, 1, pogo.Projects.New())                           // want `pogo: UpdateByID needs the input to set a column`
	pogo.Projects.UpdateAll(ctx, db, pogo.Projects.New())                               // want `UpdateAll needs the input to set a column`
	pogo.Projects.UpdateMany(ctx, db, pogo.Projects.New(), pogo.Projects.Where().ID(1)) // want `UpdateMany needs the input to set a column`
	pogo.Projects.UpdateByOrgIDAndSlug(ctx, db, 1, "api", pogo.Projects.New().Slug("web"))
}

// offsets need an order, or they skip arbitrary rows
func orders() {
	pogo.Projects.FindMany(ctx, db, pogo.Projects.Limit(10), pogo.Projects.Offset(10)) // want `pogo: Offset without Order skips arbitrary rows: sort them with pogo.Projects.Order\(\)`
	pogo.Projects.FindMany(ctx, db, pogo.Projects.Order().IDAsc(), pogo.Projects.Limit(10), pogo.Projects.Offset(10))
	pogo.Projects.Find(ctx, db, pogo.Projects.Offset(1)) // want `Offset without Order`
	// a limit picks arbitrary rows for each row in an include
	pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Projects(pogo.Projects.Limit(3))) // want `pogo: Limit without Order in an include picks arbitrary rows for each row: sort them with pogo.Projects.Order\(\)`
	pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Projects(pogo.Projects.Order().IDDesc(), pogo.Projects.Limit(3)))
	pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Projects(pogo.Projects.Include().Lanes(pogo.Lanes.Offset(1)))) // want `Offset without Order in an include`
	// a limit alone picks any rows, which can be on purpose
	pogo.Projects.FindMany(ctx, db, pogo.Projects.Limit(10))
}
