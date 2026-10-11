package postgres

import "github.com/matthewmueller/pogo"

// Dialect of Postgres's SQL
var Dialect = &pogo.Dialect{
	Name:         "postgres",
	Arrays:       true,
	Defaults:     true,
	JSONEquality: true,
	Locks:        true,
}
