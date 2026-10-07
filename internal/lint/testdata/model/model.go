// Package model finds rows for the app, like a model in MVC
package model

import (
	"context"

	"example.com/app/pogo"
	"example.com/app/pogo/lane"
	"example.com/app/pogo/org"
	"example.com/app/pogo/project"
)

func Orgs(ctx context.Context, db pogo.Tx) ([]*pogo.Org, error) { // want Orgs:`returns rows that include Projects\(Lanes\(Manager\)\)`
	return org.FindMany(ctx, db, org.Include().Projects(project.Include().Lanes(lane.Include().Manager())))
}

func Org(ctx context.Context, db pogo.Tx, id int) (*pogo.Org, error) { // want Org:`returns rows that include Members`
	row, err := org.FindByID(ctx, db, id, org.Include().Members())
	if err != nil {
		return nil, err
	}
	return row, nil
}

// rows that include different associations at each return include what they
// all do
func Either(ctx context.Context, db pogo.Tx, members bool) ([]*pogo.Org, error) { // want Either:`returns rows that include Members`
	if members {
		return org.FindMany(ctx, db, org.Include().Members())
	}
	return org.FindMany(ctx, db, org.Include().Members().Projects())
}

// rows with dynamic conditions aren't known
func Find(ctx context.Context, db pogo.Tx, conds ...org.Condition) ([]*pogo.Org, error) {
	return org.FindMany(ctx, db, conds...)
}
