package sqlite

import "github.com/matthewmueller/pogo"

// Dialect of SQLite's SQL
var Dialect = &pogo.Dialect{
	Name:            "sqlite",
	NullsFirst:      true,
	UpsertGenerated: true,
}
