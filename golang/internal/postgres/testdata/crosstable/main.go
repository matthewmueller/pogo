// Package main checks that conditions and includes from one table can't be used
// with another, that updates and deletes only take a filter, and that filters
// by related rows only take the related table's filter
package main

import (
	"context"

	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/cron"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/org"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/project"
	"github.com/matthewmueller/pogo/golang/internal/postgres/internal/pogo/team"
)

func main() {
	team.FindMany(context.Background(), nil, cron.Where().Job("standup"))
	project.FindMany(context.Background(), nil, org.Include().Projects())
	team.DeleteMany(context.Background(), nil, team.Limit(1))
	org.FindMany(context.Background(), nil, org.Where().Projects(project.OrderBy().IDAsc()))
}
