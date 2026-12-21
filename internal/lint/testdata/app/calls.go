package app

import (
	"example.com/app/pogo/lane"
	"example.com/app/pogo/org"
	"example.com/app/pogo/project"
)

// updates and deletes need a filter with a condition
func filters(slug string) {
	project.DeleteMany(ctx, db, project.Where())                            // want `pogo: DeleteMany needs a filter with a condition, or use project.DeleteAll to delete every row`
	project.DeleteMany(ctx, db, nil)                                        // want `DeleteMany needs a filter with a condition`
	project.UpdateMany(ctx, db, project.New().Slug("api"), project.Where()) // want `pogo: UpdateMany needs a filter with a condition, or use project.UpdateAll to update every row`
	project.DeleteMany(ctx, db, project.Where().Slug(slug))
	// filters by related rows are conditions too
	project.DeleteMany(ctx, db, project.Where().Lanes(lane.Where()))
	// filters built across statements aren't known
	where := project.Where()
	if slug != "" {
		where.Slug(slug)
	}
	project.DeleteMany(ctx, db, where)
	project.DeleteAll(ctx, db)
	project.ExecDeleteMany(ctx, db, project.Where())                            // want `pogo: ExecDeleteMany needs a filter with a condition, or use project.ExecDeleteAll to delete every row`
	project.ExecDeleteMany(ctx, db, nil)                                        // want `ExecDeleteMany needs a filter with a condition`
	project.ExecUpdateMany(ctx, db, project.New().Slug("api"), project.Where()) // want `pogo: ExecUpdateMany needs a filter with a condition, or use project.ExecUpdateAll to update every row`
	project.ExecDeleteMany(ctx, db, project.Where().Slug(slug))
	project.ExecDeleteAll(ctx, db)
}

// upserts need the input to set the key they upsert by
func upserts() {
	project.UpsertByOrgIDAndSlug(ctx, db, project.New().OrgID(1)) // want `pogo: UpsertByOrgIDAndSlug needs the input to set Slug`
	project.UpsertByOrgIDAndSlug(ctx, db, project.New().Slug("api").OrgID(1))
	project.UpsertByID(ctx, db, project.New().Slug("api")) // want `pogo: UpsertByID needs the input to set ID`
	project.UpsertManyByOrgIDAndSlug(ctx, db,
		project.New().OrgID(1).Slug("api"),
		project.New(), // want `pogo: UpsertManyByOrgIDAndSlug needs the input to set OrgID and Slug`
	)
	// only the created row needs the key
	project.UpsertWithByOrgIDAndSlug(ctx, db, project.New().OrgID(1).Slug("api"), project.New())
	project.UpsertWithByOrgIDAndSlug(ctx, db, project.New().OrgID(1), project.New().Slug("api")) // want `UpsertWithByOrgIDAndSlug needs the input to set Slug`
	project.FindOrCreateByOrgIDAndSlug(ctx, db, project.New().Slug("api"))                       // want `FindOrCreateByOrgIDAndSlug needs the input to set OrgID`
	// inputs built across statements aren't known
	input := project.New().OrgID(1)
	input.Slug("api")
	project.UpsertByOrgIDAndSlug(ctx, db, input)
}

// updates need the input to set a column
func updates() {
	project.UpdateByID(ctx, db, 1, project.New())                         // want `pogo: UpdateByID doesn't change anything, because the input doesn't set a column`
	project.UpdateAll(ctx, db, project.New())                             // want `UpdateAll doesn't change anything, because the input doesn't set a column`
	project.UpdateMany(ctx, db, project.New(), project.Where().ID(1))     // want `UpdateMany doesn't change anything, because the input doesn't set a column`
	project.ExecUpdateAll(ctx, db, project.New())                         // want `ExecUpdateAll doesn't change anything, because the input doesn't set a column`
	project.ExecUpdateMany(ctx, db, project.New(), project.Where().ID(1)) // want `ExecUpdateMany doesn't change anything, because the input doesn't set a column`
	project.UpdateByOrgIDAndSlug(ctx, db, 1, "api", project.New().Slug("web"))
}

// offsets need an order, or they skip arbitrary rows
func orders() {
	project.FindMany(ctx, db, project.Limit(10), project.Offset(10)) // want `pogo: Offset without OrderBy skips arbitrary rows: sort them with project.OrderBy\(\)`
	project.FindMany(ctx, db, project.OrderBy().IDAsc(), project.Limit(10), project.Offset(10))
	project.Find(ctx, db, project.Offset(1)) // want `Offset without OrderBy`
	// a limit picks arbitrary rows for each row in an include
	org.FindMany(ctx, db, org.Include().Projects(project.Limit(3))) // want `pogo: Limit without OrderBy in an include picks arbitrary rows for each row: sort them with project.OrderBy\(\)`
	org.FindMany(ctx, db, org.Include().Projects(project.OrderBy().IDDesc(), project.Limit(3)))
	org.FindMany(ctx, db, org.Include().Projects(project.Include().Lanes(lane.Offset(1)))) // want `Offset without OrderBy in an include`
	// a limit alone picks any rows, which can be on purpose
	project.FindMany(ctx, db, project.Limit(10))
	// bounded updates and deletes need both OrderBy and Limit
	project.UpdateMany(ctx, db, project.New().Slug("api"), project.Where().OrgID(1), project.Limit(10))     // want `pogo: Limit without OrderBy updates arbitrary rows: sort them with project.OrderBy\(\)`
	project.ExecUpdateMany(ctx, db, project.New().Slug("api"), project.Where().OrgID(1), project.Limit(10)) // want `pogo: Limit without OrderBy updates arbitrary rows: sort them with project.OrderBy\(\)`
	project.DeleteMany(ctx, db, project.Where().OrgID(1), project.Limit(10))                                // want `pogo: Limit without OrderBy deletes arbitrary rows: sort them with project.OrderBy\(\)`
	project.ExecDeleteMany(ctx, db, project.Where().OrgID(1), project.Limit(10))                            // want `pogo: Limit without OrderBy deletes arbitrary rows: sort them with project.OrderBy\(\)`
	project.ExecDeleteMany(ctx, db, project.Where().OrgID(1), project.OrderBy().IDAsc())                    // want `pogo: OrderBy without Limit has no effect on ExecDeleteMany: add project.Limit\(\)`
	project.ExecUpdateMany(ctx, db, project.New().Slug("api"), project.Where().OrgID(1), project.OrderBy().IDAsc(), project.Limit(10))
	project.ExecDeleteMany(ctx, db, project.Where().OrgID(1), project.OrderBy().IDAsc(), project.Limit(10))
	// OrderBy with a lock locks rows in deterministic order even without a limit
	project.ExecDeleteMany(ctx, db, project.Where().OrgID(1), project.OrderBy().IDAsc(), project.ForUpdate().SkipLocked())
	// Include and Offset aren't allowed on updates and deletes
	project.ExecDeleteMany(ctx, db, project.Where().OrgID(1), project.Offset(1)) // want `pogo: Offset can't be used with ExecDeleteMany`
	org.ExecDeleteMany(ctx, db, org.Where().ID(1), org.Include().Projects())     // want `pogo: Include can't be used with ExecDeleteMany`
}
