// Package main checks that conditions and includes from one table can't be used
// with another, and that updates and deletes only take a filter
package main

import (
	"context"

	"github.com/matthewmueller/pogo/postgresgo/internal/pogo"
)

func main() {
	pogo.Teams.FindMany(context.Background(), nil, pogo.Crons.Where().Job("standup"))
	pogo.Projects.FindMany(context.Background(), nil, pogo.Orgs.Include().Projects())
	pogo.Teams.DeleteMany(context.Background(), nil, pogo.Teams.Limit(1))
}
