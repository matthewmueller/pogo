package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/internal/registry"
)

func Inspect(ctx context.Context, log *slog.Logger, dsn string) (*pogo.Catalog, error) {
	inspector, err := Dial(ctx, log, dsn)
	if err != nil {
		return nil, err
	}
	defer inspector.Close()
	return inspector.Inspect(ctx)
}

type Inspector struct {
	db  *sql.DB
	log *slog.Logger
	reg *registry.Registry
}

var _ pogo.Inspector = (*Inspector)(nil)

func (c *Inspector) Close() error {
	return c.db.Close()
}

// Inspect the tables of the main database. SQLite doesn't have enums,
// composite types, domains or functions, and it only keeps check constraints
// and comments in the SQL that created the table, so those aren't inspected.
func (c *Inspector) Inspect(ctx context.Context) (*pogo.Catalog, error) {
	log := c.log.With("method", "inspect")
	tables, err := c.inspectTables(ctx)
	if err != nil {
		return nil, err
	}
	for _, table := range tables {
		if err := c.inspectColumns(ctx, table); err != nil {
			return nil, err
		}
		if err := c.inspectUniques(ctx, table); err != nil {
			return nil, err
		}
	}
	// foreign keys reference the columns of other tables
	for _, table := range tables {
		if err := c.inspectForeigns(ctx, log, table, tables); err != nil {
			return nil, err
		}
	}
	return &pogo.Catalog{Tables: tables}, nil
}

func (c *Inspector) inspectTables(ctx context.Context) (tables []*pogo.Table, err error) {
	const query = `
		SELECT name, sql LIKE 'CREATE VIRTUAL TABLE%' AS virtual
		FROM sqlite_schema
		WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\'
		ORDER BY name
	`
	rows, err := c.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	virtuals := map[string]bool{}
	for rows.Next() {
		table := new(pogo.Table)
		var virtual bool
		if err := rows.Scan(&table.Name, &virtual); err != nil {
			return nil, err
		}
		if virtual {
			virtuals[table.Name] = true
			continue
		}
		tables = append(tables, table)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// skip the shadow tables that store a virtual table's data, which are named
	// for the virtual table before their last underscore (e.g. documents_fts_content)
	// Ref: https://sqlite.org/vtab.html#xshadowname
	return slices.DeleteFunc(tables, func(table *pogo.Table) bool {
		i := strings.LastIndex(table.Name, "_")
		return i > 0 && virtuals[table.Name[:i]]
	}), nil
}

func (c *Inspector) inspectColumns(ctx context.Context, table *pogo.Table) error {
	const query = `
		SELECT cid, name, type, "notnull", dflt_value, pk, hidden
		FROM pragma_table_xinfo(?)
		WHERE hidden != 1 -- the hidden columns of virtual tables
		ORDER BY cid
	`
	rows, err := c.db.QueryContext(ctx, query, table.Name)
	if err != nil {
		return err
	}
	defer rows.Close()
	var primaries []*pogo.Column
	var positions []int
	var pkType string // declared type of the primary key's first column
	for rows.Next() {
		column := new(pogo.Column)
		var declared string
		var notNull bool
		var pk, hidden int
		if err := rows.Scan(&column.Order, &column.Name, &declared, &notNull, &column.Default, &pk, &hidden); err != nil {
			return err
		}
		column.Nullable = !notNull
		switch hidden {
		case 2:
			column.Generated = 'v'
		case 3:
			column.Generated = 's'
		}
		column.Type, err = convert(c.reg, declared)
		if err != nil {
			return fmt.Errorf("sqlite: unable to convert the type of %q.%q: %w", table.Name, column.Name, err)
		}
		table.Columns = append(table.Columns, column)
		if pk > 0 {
			primaries = append(primaries, column)
			positions = append(positions, pk)
		}
		if pk == 1 {
			pkType = declared
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(primaries) == 0 {
		return nil
	}
	// pk is the column's position in the primary key
	sorted := make([]*pogo.Column, len(primaries))
	for i, column := range primaries {
		sorted[positions[i]-1] = column
	}
	table.PrimaryKey = &pogo.PrimaryKey{Name: table.Name + "_pkey", Columns: sorted}
	// an INTEGER PRIMARY KEY is an alias for the rowid, which is never NULL even
	// when it isn't declared NOT NULL. Tables without a rowid don't have one.
	// Ref: https://sqlite.org/lang_createtable.html#rowid
	if len(sorted) != 1 || !strings.EqualFold(pkType, "integer") {
		return nil
	}
	rowid, err := c.hasRowid(ctx, table)
	if err != nil {
		return err
	}
	if rowid {
		sorted[0].Nullable = false
	}
	return nil
}

// hasRowid is false for WITHOUT ROWID tables, whose primary key is an index
func (c *Inspector) hasRowid(ctx context.Context, table *pogo.Table) (bool, error) {
	const query = `
		SELECT count(*) = 0
		FROM pragma_index_list(?)
		WHERE origin = 'pk'
	`
	var rowid bool
	if err := c.db.QueryRowContext(ctx, query, table.Name).Scan(&rowid); err != nil {
		return false, err
	}
	return rowid, nil
}

// inspectUniques finds the unique constraints and unique indexes, which both
// work as ON CONFLICT targets. Partial indexes and indexes on expressions
// can't identify a row by their columns, so they're skipped.
func (c *Inspector) inspectUniques(ctx context.Context, table *pogo.Table) error {
	const query = `
		SELECT il.name, il.origin, ii.cid, ii.name
		FROM pragma_index_list(?) AS il
		JOIN pragma_index_info(il.name) AS ii
		WHERE il."unique" AND il.partial = 0 AND il.origin IN ('u', 'c')
		ORDER BY il.name, ii.seqno
	`
	rows, err := c.db.QueryContext(ctx, query, table.Name)
	if err != nil {
		return err
	}
	defer rows.Close()
	type index struct {
		name    string
		origin  string
		columns []string
		skip    bool
	}
	var indexes []*index
	for rows.Next() {
		var name, origin string
		var cid int
		var column sql.NullString
		if err := rows.Scan(&name, &origin, &cid, &column); err != nil {
			return err
		}
		if len(indexes) == 0 || indexes[len(indexes)-1].name != name {
			indexes = append(indexes, &index{name: name, origin: origin})
		}
		index := indexes[len(indexes)-1]
		index.columns = append(index.columns, column.String)
		// expressions and the rowid don't have a column
		index.skip = index.skip || cid < 0
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, index := range indexes {
		if index.skip {
			continue
		}
		unique := &pogo.UniqueConstraint{Name: index.name, Columns: lookup(table, index.columns)}
		// constraints aren't named, so name them like Postgres does
		if index.origin == "u" {
			unique.Name = table.Name + "_" + columnNames(unique.Columns) + "_key"
		}
		table.UniqueConstraints = append(table.UniqueConstraints, unique)
	}
	slices.SortFunc(table.UniqueConstraints, func(a, b *pogo.UniqueConstraint) int {
		return strings.Compare(a.Name, b.Name)
	})
	return nil
}

// inspectForeigns finds the foreign keys, keeping the columns of composite
// keys paired with the columns they reference
func (c *Inspector) inspectForeigns(ctx context.Context, log *slog.Logger, table *pogo.Table, tables []*pogo.Table) error {
	const query = `
		SELECT id, "table", "from", "to", on_update, on_delete
		FROM pragma_foreign_key_list(?)
		ORDER BY id, seq
	`
	rows, err := c.db.QueryContext(ctx, query, table.Name)
	if err != nil {
		return err
	}
	defer rows.Close()
	type reference struct {
		id      int
		table   string
		from    []string
		to      []sql.NullString
		foreign *pogo.ForeignKey
	}
	var references []*reference
	for rows.Next() {
		var id int
		var to sql.NullString
		var name, from string
		foreign := new(pogo.ForeignKey)
		if err := rows.Scan(&id, &name, &from, &to, &foreign.OnUpdate, &foreign.OnDelete); err != nil {
			return err
		}
		if len(references) == 0 || references[len(references)-1].id != id {
			references = append(references, &reference{id: id, table: name, foreign: foreign})
		}
		ref := references[len(references)-1]
		ref.from = append(ref.from, from)
		ref.to = append(ref.to, to)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, ref := range references {
		foreign := ref.foreign
		foreign.Columns = lookup(table, ref.from)
		foreign.Name = table.Name + "_" + columnNames(foreign.Columns) + "_fkey"
		// table names are case insensitive in SQLite
		i := slices.IndexFunc(tables, func(t *pogo.Table) bool { return strings.EqualFold(t.Name, ref.table) })
		if i < 0 {
			log.Debug("sqlite: skipping foreign key to a table that doesn't exist", "table", table.Name, "foreign_key", foreign.Name)
			continue
		}
		reference := &pogo.ForeignReference{Table: tables[i]}
		// without columns, the foreign key references the primary key
		if ref.to[0].Valid {
			names := make([]string, len(ref.to))
			for i, to := range ref.to {
				names[i] = to.String
			}
			reference.Columns = lookup(reference.Table, names)
		} else if reference.Table.PrimaryKey != nil {
			reference.Columns = reference.Table.PrimaryKey.Columns
		}
		if len(foreign.Columns) != len(ref.from) || len(reference.Columns) != len(ref.from) {
			log.Debug("sqlite: skipping foreign key with columns that don't exist", "table", table.Name, "foreign_key", foreign.Name)
			continue
		}
		foreign.Reference = reference
		table.ForeignKeys = append(table.ForeignKeys, foreign)
	}
	slices.SortFunc(table.ForeignKeys, func(a, b *pogo.ForeignKey) int {
		return strings.Compare(a.Name, b.Name)
	})
	return nil
}

// lookup the table's columns by name, which are case insensitive in SQLite
func lookup(table *pogo.Table, names []string) (columns []*pogo.Column) {
	for _, name := range names {
		i := slices.IndexFunc(table.Columns, func(column *pogo.Column) bool { return strings.EqualFold(column.Name, name) })
		if i >= 0 {
			columns = append(columns, table.Columns[i])
		}
	}
	return columns
}

// columnNames joins the column names for naming constraints (e.g. team_id_name)
func columnNames(columns []*pogo.Column) string {
	names := make([]string, len(columns))
	for i, column := range columns {
		names[i] = column.Name
	}
	return strings.Join(names, "_")
}
