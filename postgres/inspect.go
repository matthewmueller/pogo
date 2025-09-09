package postgres

import (
	"context"
	"log/slog"

	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/internal/timer"
)

func (c *Client) Inspect(ctx context.Context) (schema *pogo.Schema, err error) {
	log := c.log.With("method", "inspect")
	defer timer.Start(log, "inspecting the database").Stop(&err)

	// Inspect the enums
	enums, err := c.inspectEnums(ctx, log)
	if err != nil {
		return nil, err
	}

	// Inspect the tables
	tables, err := c.inspectTables(ctx, log)
	if err != nil {
		return nil, err
	}

	// Inspect the columns of each table
	for _, table := range tables {
		columns, err := c.inspectColumns(ctx, log, table)
		if err != nil {
			return nil, err
		}
		table.Columns = append(table.Columns, columns...)
	}

	return &pogo.Schema{
		Enums:  enums,
		Tables: tables,
	}, nil
}

func (c *Client) inspectEnums(ctx context.Context, log *slog.Logger) (enums []*pogo.Enum, err error) {
	defer timer.Start(log, "inspecting enums").Stop(&err)

	// Query the catalog for enums
	const sql = `
		SELECT
			t.typname AS enum_name,
			n.nspname AS schema_name,
			array_agg(e.enumlabel ORDER BY e.enumsortorder) AS enum_values
		FROM pg_type AS t
		JOIN pg_namespace AS n ON n.oid = t.typnamespace
		JOIN pg_enum AS e ON e.enumtypid = t.oid
		WHERE n.nspname = ANY (current_schemas(false))
		GROUP BY t.typname, n.nspname
		ORDER BY t.typname
	`
	rows, err := c.db.Query(ctx, sql)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// Scan over each row to create enums
	for rows.Next() {
		var enum pogo.Enum
		if err := rows.Scan(&enum.Name, &enum.Schema, &enum.Values); err != nil {
			return nil, err
		}
		enums = append(enums, &enum)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return enums, nil
}

func (c *Client) inspectTables(ctx context.Context, log *slog.Logger) (tables []*pogo.Table, err error) {
	defer timer.Start(log, "inspecting tables").Stop(&err)

	// Query the catalog for tables
	const sql = `
		SELECT
			schemaname AS schema_name,
			tablename AS table_name
		FROM pg_tables
		WHERE schemaname = ANY (current_schemas(false))
		ORDER BY tablename;
	`
	rows, err := c.db.Query(ctx, sql)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// Scan over each row to create enums
	for rows.Next() {
		var table pogo.Table
		if err := rows.Scan(&table.Schema, &table.Name); err != nil {
			return nil, err
		}
		tables = append(tables, &table)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return tables, nil
}

func (c *Client) inspectColumns(ctx context.Context, log *slog.Logger, table *pogo.Table) (columns []*pogo.Column, err error) {
	defer timer.Start(log.With("table", table.Name), "inspecting columns").Stop(&err)

	// Query the catalog for columns
	const sql = `
		SELECT
			a.attname                            AS column_name,
			format_type(a.atttypid, a.atttypmod) AS data_type,
			NOT a.attnotnull                     AS nullable,
			col_description(c.oid, a.attnum)     AS comment,
			pg_get_expr(ad.adbin, ad.adrelid)    AS default_value,
			a.attidentity                        AS identity,
			a.attgenerated                       AS generated
		FROM pg_attribute a
		JOIN pg_class     c  ON c.oid = a.attrelid
		JOIN pg_namespace n  ON n.oid = c.relnamespace
		LEFT JOIN pg_attrdef ad ON ad.adrelid = c.oid AND ad.adnum = a.attnum
		WHERE a.attisdropped = false
			AND a.attnum > 0
			AND n.nspname = $1
			AND c.relname = $2
			AND c.relkind IN ('r','p')           -- ordinary + partitioned tables
		ORDER BY a.attnum;
	`
	rows, err := c.db.Query(ctx, sql, table.Schema, table.Name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// Scan over each row to create enums
	for rows.Next() {
		var column pogo.Column
		// var dataType string
		if err := rows.Scan(
			&column.Name,
			&column.Type,
			&column.Nullable,
			&column.Comment,
			&column.Default,
			&column.Identity,
			&column.Generated,
		); err != nil {
			return nil, err
		}
		columns = append(columns, &column)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return columns, nil
}
