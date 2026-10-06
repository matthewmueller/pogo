// Package main checks that conditions and includes from one table can't be used with another
package main

import (
	"context"

	"github.com/matthewmueller/pogo/postgresgo/internal/pogo"
)

func main() {
	pogo.Teams.FindMany(context.Background(), nil, pogo.Crons.Where().Job("standup"))
	pogo.Projects.FindMany(context.Background(), nil, pogo.Orgs.Include().Projects())
}
