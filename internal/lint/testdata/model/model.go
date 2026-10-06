// Package model finds rows for the app, like a model in MVC
package model

import (
	"context"

	"example.com/app/pogo"
)

func Orgs(ctx context.Context, db pogo.DB) ([]*pogo.Org, error) { // want Orgs:`returns rows that include Projects\(Lanes\(Manager\)\)`
	return pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Projects(pogo.Projects.Include().Lanes(pogo.Lanes.Include().Manager())))
}

func Org(ctx context.Context, db pogo.DB, id int) (*pogo.Org, error) { // want Org:`returns rows that include Members`
	org, err := pogo.Orgs.FindByID(ctx, db, id, pogo.Orgs.Include().Members())
	if err != nil {
		return nil, err
	}
	return org, nil
}

// rows that include different associations at each return include what they
// all do
func Either(ctx context.Context, db pogo.DB, members bool) ([]*pogo.Org, error) { // want Either:`returns rows that include Members`
	if members {
		return pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Members())
	}
	return pogo.Orgs.FindMany(ctx, db, pogo.Orgs.Include().Members().Projects())
}

// rows with dynamic conditions aren't known
func Find(ctx context.Context, db pogo.DB, conds ...pogo.OrgsCondition) ([]*pogo.Org, error) {
	return pogo.Orgs.FindMany(ctx, db, conds...)
}
