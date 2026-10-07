package golang

import (
	"fmt"

	"github.com/matthewmueller/pogo"
)

// driver is the Go client of a database, whose runtime the root package has
type driver struct {
	runtime     string // template of the driver's runtime (e.g. postgres.gotext), generated as postgres.go
	databaseSQL bool   // database/sql, which scans rows by their fields and needs times and JSON written in the database's format
}

// drivers by the name of the dialect: pgx for Postgres and database/sql for
// SQLite
var drivers = map[string]*driver{
	"postgres": {runtime: "postgres.gotext"},
	"sqlite":   {runtime: "sqlite.gotext", databaseSQL: true},
}

// target is what the tables are generated for
type target struct {
	root    string        // name of the root package, which has the rows
	dialect *pogo.Dialect // SQL of the database
	driver  *driver       // Go client of the database
}

// newTarget for the root package and the dialect
func newTarget(root string, dialect *pogo.Dialect) (*target, error) {
	driver, ok := drivers[dialect.Name]
	if !ok {
		return nil, fmt.Errorf("golang: no Go driver for %s", dialect.Name)
	}
	return &target{root, dialect, driver}, nil
}
