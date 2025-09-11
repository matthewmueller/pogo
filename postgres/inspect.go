package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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

	// Inspect the primary keys
	for _, table := range tables {
		primary, err := c.inspectPrimary(ctx, log, table, table.Columns)
		if err != nil {
			return nil, err
		}
		table.PrimaryKey = primary
	}

	// Inspect the unique constraints
	for _, table := range tables {
		uniques, err := c.inspectUniques(ctx, log, table, table.Columns)
		if err != nil {
			return nil, err
		}
		table.UniqueConstraints = append(table.UniqueConstraints, uniques...)
	}

	// Inspect the check constraints
	for _, table := range tables {
		checks, err := c.inspectChecks(ctx, log, table, table.Columns)
		if err != nil {
			return nil, err
		}
		table.CheckConstraints = append(table.CheckConstraints, checks...)
	}

	// Inspect the foreign keys
	for _, table := range tables {
		foreigns, err := c.inspectForeigns(ctx, log, table, table.Columns, tables)
		if err != nil {
			return nil, err
		}
		table.ForeignKeys = append(table.ForeignKeys, foreigns...)
	}

	// Inspect the procedures
	procedures, err := c.inspectProcedures(ctx, log)
	if err != nil {
		return nil, err
	}

	// Inspect the functions
	functions, err := c.inspectFunctions(ctx, log)
	if err != nil {
		return nil, err
	}

	return &pogo.Schema{
		Enums:      enums,
		Tables:     tables,
		Procedures: procedures,
		Functions:  functions,
	}, nil
}

func (c *Client) inspectEnums(ctx context.Context, log *slog.Logger) (enums []*pogo.Enum, err error) {
	defer timer.Start(log, "inspecting enums").Stop(&err)

	// Query the catalog for enums
	const query = `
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
	rows, err := c.db.Query(ctx, query)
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
			c.oid     AS oid,
			n.nspname AS schema_name,
			c.relname AS table_name,
			obj_description(c.oid, 'pg_class') AS comment
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = ANY (current_schemas(false))
			AND c.relkind IN ('r','p')   -- ordinary + partitioned tables
			AND pg_table_is_visible(c.oid)
		ORDER BY c.relname;
	`
	rows, err := c.db.Query(ctx, sql)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// Scan over each row to create enums
	for rows.Next() {
		var table pogo.Table
		if err := rows.Scan(&table.OID, &table.Schema, &table.Name, &table.Comment); err != nil {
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
	const query = `
		SELECT
			a.attnum                             AS ordinal,
			a.attname                            AS column_name,
			format_type(a.atttypid, a.atttypmod) AS data_type,
			NOT a.attnotnull                     AS nullable,
			col_description($1::oid, a.attnum)   AS comment,
			pg_get_expr(ad.adbin, ad.adrelid)    AS default_value,
			a.attidentity                        AS identity,
			a.attgenerated                       AS generated
		FROM pg_attribute a
		LEFT JOIN pg_attrdef ad
			ON ad.adrelid = a.attrelid AND ad.adnum = a.attnum
		WHERE a.attrelid = $1::oid
			AND a.attnum > 0
			AND a.attisdropped = false
		ORDER BY a.attnum;
	`
	rows, err := c.db.Query(ctx, query, table.OID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// Scan over each row to create enums
	for rows.Next() {
		var column pogo.Column
		// var dataType string
		if err := rows.Scan(
			&column.Order,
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

func (c *Client) inspectPrimary(ctx context.Context, log *slog.Logger, table *pogo.Table, columns []*pogo.Column) (primary *pogo.PrimaryKey, err error) {
	defer timer.Start(log.With("table", table.Name), "inspecting primary key").Stop(&err)

	// Query the catalog for primary key
	const query = `
		WITH pk AS (
			SELECT con.conname, con.conkey
			FROM pg_constraint con
			WHERE con.conrelid = $1::oid
				AND con.contype  = 'p'
		)
		SELECT
			pk.conname AS name,
			ARRAY_AGG(a.attname ORDER BY k.pos) AS column_names
		FROM pk
		JOIN LATERAL unnest(pk.conkey) WITH ORDINALITY AS k(attnum, pos) ON TRUE
		JOIN pg_attribute a
			ON a.attrelid = $1::oid AND a.attnum = k.attnum
		GROUP BY pk.conname;
	`
	row := c.db.QueryRow(ctx, query, table.OID)

	primary = &pogo.PrimaryKey{}
	var columnNames []string
	if err := row.Scan(&primary.Name, &columnNames); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil // table truly has no PK
		}
		return nil, err
	}

	// Match the column names to the columns in the table
	for _, columnName := range columnNames {
		for _, column := range columns {
			if column.Name == columnName {
				primary.Columns = append(primary.Columns, column)
				break
			}
		}
	}

	return primary, nil
}

func (c *Client) inspectUniques(ctx context.Context, log *slog.Logger, table *pogo.Table, columns []*pogo.Column) (uniques []*pogo.UniqueConstraint, err error) {
	defer timer.Start(log.With("table", table.Name), "inspecting unique constraints").Stop(&err)

	// Query the catalog for primary key
	const query = `
		WITH uq AS (
			SELECT con.conname, con.conkey
			FROM pg_constraint con
			WHERE con.conrelid = $1::oid
				AND con.contype  = 'u'
		)
		SELECT
			uq.conname AS name,
			ARRAY_AGG(a.attname ORDER BY k.pos) AS column_names
		FROM uq
		JOIN LATERAL unnest(uq.conkey) WITH ORDINALITY AS k(attnum, pos) ON TRUE
		JOIN pg_attribute a
			ON a.attrelid = $1::oid AND a.attnum = k.attnum
		GROUP BY uq.conname
		ORDER BY uq.conname;
	`

	rows, err := c.db.Query(ctx, query, table.OID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// Build a map of column name to column pointer for easy lookup
	columnMap := make(map[string]*pogo.Column, len(columns))
	for _, col := range columns {
		columnMap[col.Name] = col
	}

	for rows.Next() {
		unique := &pogo.UniqueConstraint{}
		columnNames := []string{}
		if err := rows.Scan(&unique.Name, &columnNames); err != nil {
			return nil, err
		}
		for _, column := range columnNames {
			if column, ok := columnMap[column]; ok {
				unique.Columns = append(unique.Columns, column)
			}
		}
		uniques = append(uniques, unique)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return uniques, nil
}

func (c *Client) inspectForeigns(ctx context.Context, log *slog.Logger, table *pogo.Table, columns []*pogo.Column, references []*pogo.Table) (foreigns []*pogo.ForeignKey, err error) {
	defer timer.Start(log.With("table", table.Name), "inspecting foreign keys").Stop(&err)

	// Query the catalog for primary key
	const query = `
		SELECT
			con.conname                                                   AS name,
			ARRAY_AGG(lc.attname ORDER BY ord_local.local_pos)            AS local_columns,
			rc.oid                                                        AS reference_oid,
			ARRAY_AGG(rca.attname ORDER BY ord_ref.ref_pos)               AS reference_columns,
			CASE con.confupdtype
				WHEN 'c' THEN 'CASCADE' WHEN 'n' THEN 'SET NULL'
				WHEN 'd' THEN 'SET DEFAULT' WHEN 'r' THEN 'RESTRICT'
				ELSE 'NO ACTION'
			END                                                           AS on_update,
			CASE con.confdeltype
				WHEN 'c' THEN 'CASCADE' WHEN 'n' THEN 'SET NULL'
				WHEN 'd' THEN 'SET DEFAULT' WHEN 'r' THEN 'RESTRICT'
				ELSE 'NO ACTION'
			END                                                           AS on_delete,
			CASE
				WHEN NOT con.condeferrable THEN 'NOT DEFERRABLE'
				WHEN con.condeferred       THEN 'DEFERRABLE INITIALLY DEFERRED'
				ELSE                           'DEFERRABLE INITIALLY IMMEDIATE'
			END                                                           AS deferrable
		FROM pg_constraint con
		JOIN pg_class c  ON c.oid  = con.conrelid
		JOIN pg_class rc ON rc.oid = con.confrelid
		JOIN LATERAL unnest(con.conkey)  WITH ORDINALITY AS ord_local(attnum, local_pos) ON TRUE
		JOIN pg_attribute lc  ON lc.attrelid  = c.oid  AND lc.attnum  = ord_local.attnum
		JOIN LATERAL unnest(con.confkey) WITH ORDINALITY AS ord_ref(attnum, ref_pos) ON TRUE
		JOIN pg_attribute rca ON rca.attrelid = rc.oid AND rca.attnum = ord_ref.attnum
		WHERE con.contype = 'f'
			AND con.conrelid = $1::oid
		GROUP BY con.conname, rc.oid, con.confupdtype, con.confdeltype, con.condeferrable, con.condeferred
		ORDER BY con.conname;
	`

	rows, err := c.db.Query(ctx, query, table.OID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// Build a map of column name to column pointer for easy lookup
	columnMap := make(map[string]*pogo.Column, len(columns))
	for _, col := range columns {
		columnMap[col.Name] = col
	}

	// Build a map of table OID to table pointer for easy lookup
	tableMap := make(map[uint32]*pogo.Table, len(references))
	for _, table := range references {
		tableMap[table.OID] = table
	}

	for rows.Next() {
		foreign := &pogo.ForeignKey{}
		localColumns := []string{}
		referenceOid := uint32(0)
		referenceColumns := []string{}
		if err := rows.Scan(
			&foreign.Name,
			&localColumns,
			&referenceOid,
			&referenceColumns,
			&foreign.OnUpdate,
			&foreign.OnDelete,
			&foreign.Deferrable,
		); err != nil {
			return nil, err
		}
		for _, column := range localColumns {
			if column, ok := columnMap[column]; ok {
				foreign.Columns = append(foreign.Columns, column)
			}
		}

		// Lookup the reference table by OID
		referenceTable, ok := tableMap[referenceOid]
		if !ok {
			return nil, fmt.Errorf("reference table for %q not found", foreign.Name)
		}
		foreign.Reference = &pogo.ForeignReference{
			Table: referenceTable,
		}
		for _, referenceColumn := range referenceColumns {
			for _, column := range referenceTable.Columns {
				if column.Name == referenceColumn {
					foreign.Reference.Columns = append(foreign.Reference.Columns, column)
					break
				}
			}
		}

		foreigns = append(foreigns, foreign)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return foreigns, nil
}

func (c *Client) inspectChecks(ctx context.Context, log *slog.Logger, table *pogo.Table, columns []*pogo.Column) (checks []*pogo.CheckConstraint, err error) {
	defer timer.Start(log.With("table", table.Name), "inspecting check constraints").Stop(&err)

	const query = `
    SELECT
      con.conname                                 AS name,
      pg_get_expr(con.conbin, con.conrelid, true) AS expr,
      COALESCE(
        ARRAY_AGG(att.attname ORDER BY k.pos)
          FILTER (WHERE att.attname IS NOT NULL),
        '{}'
      )                                           AS column_names,
      con.connoinherit                            AS no_inherit,
      NOT con.convalidated                        AS not_valid
    FROM pg_constraint con
    LEFT JOIN LATERAL unnest(con.conkey) WITH ORDINALITY AS k(attnum, pos)
           ON con.conkey IS NOT NULL
    LEFT JOIN pg_attribute att
           ON att.attrelid = con.conrelid AND att.attnum = k.attnum
    WHERE con.contype = 'c'
      AND con.conrelid = $1::oid
    GROUP BY con.conname, con.oid, con.connoinherit, con.convalidated
    ORDER BY con.conname;
	`

	rows, err := c.db.Query(ctx, query, table.OID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	columnMap := make(map[string]*pogo.Column, len(columns))
	for _, col := range columns {
		columnMap[col.Name] = col
	}

	for rows.Next() {
		check := &pogo.CheckConstraint{}
		columnNames := []string{}
		if err := rows.Scan(&check.Name, &check.Expr, &columnNames, &check.NoInherit, &check.NotValid); err != nil {
			return nil, err
		}

		for _, n := range columnNames {
			if column, ok := columnMap[n]; ok {
				check.Columns = append(check.Columns, column)
			}
		}

		checks = append(checks, check)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return checks, nil
}

func (c *Client) inspectProcedures(ctx context.Context, log *slog.Logger) (procedures []*pogo.Procedure, err error) {
	defer timer.Start(log, "inspecting procedures").Stop(&err)

	// Query the catalog for procedures
	const query = `
		WITH base AS (
			SELECT
				p.oid::int4                              AS oid,
				n.nspname                                AS schema,
				p.proname                                AS name,
				l.lanname                                AS language,
				p.proallargtypes,
				p.proargtypes,
				p.proargnames,
				p.proargmodes,
				d.description                            AS comment
			FROM pg_proc p
			JOIN pg_namespace n ON n.oid = p.pronamespace
			JOIN pg_language  l ON l.oid = p.prolang
			LEFT JOIN pg_description d ON d.objoid = p.oid AND d.objsubid = 0
			WHERE p.prokind = 'p'                                  -- procedures only
				AND n.nspname = ANY (current_schemas(false))         -- limit to search_path; drop to scan all
		),
		args AS (
			SELECT
				b.oid,
				json_agg(
					json_build_object(
						'name', an.name,
						'mode', CASE am.mode
											WHEN 'i' THEN 'in'
											WHEN 'o' THEN 'out'
											WHEN 'b' THEN 'inout'
											WHEN 'v' THEN 'variadic'
											WHEN 't' THEN 'table'
											ELSE 'in'
										END,
						'type', (atyp.oid::regtype)::text
					)
					ORDER BY atyp.ord
				) FILTER (WHERE atyp.oid IS NOT NULL) AS params
			FROM base b
			-- Prefer proallargtypes; fallback to proargtypes (oidvector) via text→oid[] cast.
			LEFT JOIN LATERAL unnest(
				COALESCE(
					b.proallargtypes,
					string_to_array(b.proargtypes::text, ' ')::oid[]
				)
			) WITH ORDINALITY AS atyp(oid, ord) ON TRUE
			LEFT JOIN LATERAL unnest(b.proargnames) WITH ORDINALITY  AS an(name, ord) ON an.ord = atyp.ord
			LEFT JOIN LATERAL unnest(b.proargmodes) WITH ORDINALITY  AS am(mode, ord) ON am.ord = atyp.ord
			GROUP BY b.oid
		)
		SELECT
			b.oid,
			b.schema,
			b.name,
			b.language,
			COALESCE(a.params, '[]'::json) AS params,
			b.comment
		FROM base b
		LEFT JOIN args a ON a.oid = b.oid
		ORDER BY b.schema, b.name;
	`
	rows, err := c.db.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// Scan over each row to create procedures
	for rows.Next() {
		var p pogo.Procedure
		var paramsJSON []byte
		if err := rows.Scan(&p.OID, &p.Schema, &p.Name, &p.Language, &paramsJSON, &p.Comment); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(paramsJSON, &p.Params); err != nil {
			return nil, err
		}
		procedures = append(procedures, &p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return procedures, nil
}

func (c *Client) inspectFunctions(ctx context.Context, log *slog.Logger) (fns []*pogo.Function, err error) {
	defer timer.Start(log, "inspecting functions").Stop(&err)

	const query = `
		with base as (
			select
				p.oid::int4                               as oid,
				n.nspname                                 as schema,
				p.proname                                 as name,
				l.lanname                                 as language,
				p.proretset                               as is_set,
				(p.prorettype::regtype)::text             as result_type,
				p.proallargtypes,
				p.proargtypes,
				p.proargnames,
				p.proargmodes,
				d.description                             as comment
			from pg_proc p
			join pg_namespace n on n.oid = p.pronamespace
			join pg_language  l on l.oid = p.prolang
			left join pg_description d on d.objoid = p.oid and d.objsubid = 0
			where p.prokind = 'f'                                   -- functions
				and n.nspname = any (current_schemas(false))          -- limit to search_path
		),
		-- Params (all args, ordered)
		params as (
			select
				b.oid,
				json_agg(
					json_build_object(
						'name', an.name,
						'mode', case am.mode
											when 'i' then 'in'
											when 'o' then 'out'
											when 'b' then 'inout'
											when 'v' then 'variadic'
											when 't' then 'table'
											else 'in'
										end,
						'type', (atyp.oid::regtype)::text
					)
					order by atyp.ord
				) filter (where atyp.oid is not null) as params_json
			from base b
			left join lateral unnest(
				coalesce(
					b.proallargtypes,
					string_to_array(b.proargtypes::text, ' ')::oid[]
				)
			) with ordinality as atyp(oid, ord) on true
			left join lateral unnest(b.proargnames) with ordinality as an(name, ord) on an.ord = atyp.ord
			left join lateral unnest(b.proargmodes) with ordinality as am(mode, ord) on am.ord = atyp.ord
			group by b.oid
		),
		-- OUT/TABLE result columns (if any)
		outcols as (
			select
				b.oid,
				json_agg(
					json_build_object(
						'name', coalesce(an.name, ''),                -- OUT/TABLE should have names; fallback to ""
						'type', (atyp.oid::regtype)::text
					)
					order by atyp.ord
				) filter (where am.mode in ('o','b','t')) as out_json
			from base b
			left join lateral unnest(
				coalesce(
					b.proallargtypes,
					string_to_array(b.proargtypes::text, ' ')::oid[]
				)
			) with ordinality as atyp(oid, ord) on true
			left join lateral unnest(b.proargnames) with ordinality as an(name, ord) on an.ord = atyp.ord
			left join lateral unnest(b.proargmodes) with ordinality as am(mode, ord) on am.ord = atyp.ord
			group by b.oid
		)
		select
			b.oid,
			b.schema,
			b.name,
			b.language,
			b.is_set,
			coalesce(p.params_json, '[]'::json) as params_json,
			-- Prefer OUT/TABLE columns when present; otherwise a single scalar/composite column.
			case
				when o.out_json is not null then o.out_json
				else json_build_array(json_build_object('name','', 'type', b.result_type))
			end as results_json,
			b.comment
		from base b
		left join params p on p.oid = b.oid
		left join outcols o on o.oid = b.oid
		order by b.schema, b.name;
	`
	rows, err := c.db.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var fn pogo.Function
		var paramsJSON, resultsJSON []byte
		if err := rows.Scan(
			&fn.OID, &fn.Schema, &fn.Name, &fn.Language,
			&fn.IsSet, &paramsJSON, &resultsJSON, &fn.Comment,
		); err != nil {
			return nil, err
		}

		// Params
		if err := json.Unmarshal(paramsJSON, &fn.Params); err != nil {
			return nil, err
		}

		// Results
		if err := json.Unmarshal(resultsJSON, &fn.Results); err != nil {
			return nil, err
		}

		fns = append(fns, &fn)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return fns, nil
}
