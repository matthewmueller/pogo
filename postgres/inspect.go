package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"sort"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/internal/registry"
	"github.com/matthewmueller/pogo/types"
)

func Inspect(ctx context.Context, log *slog.Logger, dsn string) (*pogo.Catalog, error) {
	inspector, err := Dial(ctx, log, dsn)
	if err != nil {
		return nil, err
	}
	defer inspector.Close()

	schema, err := inspector.Inspect(ctx)
	if err != nil {
		return nil, err
	}
	return schema, nil
}

type Inspector struct {
	db  *pgxpool.Pool
	log *slog.Logger
	reg *registry.Registry
}

var _ pogo.Inspector = (*Inspector)(nil)

func (c *Inspector) Close() error {
	c.db.Close()
	return nil
}

func (c *Inspector) Inspect(ctx context.Context) (catalog *pogo.Catalog, err error) {
	// Inspect the enums
	enums, err := c.inspectEnums(ctx)
	if err != nil {
		return nil, err
	}

	domains, err := c.inspectDomains(ctx)
	if err != nil {
		return nil, err
	}

	composites, err := c.inspectComposites(ctx)
	if err != nil {
		return nil, err
	}

	// Inspect the tables
	tables, err := c.inspectTables(ctx)
	if err != nil {
		return nil, err
	}

	// Inspect the columns and constraints of every table, with a query each
	byOID := make(map[uint32]*pogo.Table, len(tables))
	oids := make([]uint32, len(tables))
	for i, table := range tables {
		byOID[table.OID], oids[i] = table, table.OID
	}
	if err := c.inspectColumns(ctx, byOID, oids); err != nil {
		return nil, err
	}
	if err := c.inspectKeys(ctx, byOID, oids); err != nil {
		return nil, err
	}
	if err := c.inspectChecks(ctx, byOID, oids); err != nil {
		return nil, err
	}
	// foreign keys reference the columns of other tables
	if err := c.inspectForeigns(ctx, byOID, oids); err != nil {
		return nil, err
	}

	// Inspect the procedures
	procedures, err := c.inspectProcedures(ctx)
	if err != nil {
		return nil, err
	}

	// Inspect the functions
	functions, err := c.inspectFunctions(ctx)
	if err != nil {
		return nil, err
	}

	return &pogo.Catalog{
		Enums:      enums,
		Composites: composites,
		Tables:     tables,
		Procedures: procedures,
		Functions:  functions,
		Domains:    domains,
	}, nil
}

func (c *Inspector) inspectEnums(ctx context.Context) (enums []*types.Enum, err error) {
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
		var enum types.Enum
		if err := rows.Scan(&enum.Name, &enum.Schema, &enum.Values); err != nil {
			return nil, err
		}
		enums = append(enums, &enum)
		// Insert into the registry
		c.reg.Put(enum.Schema, enum.Name, &enum)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return enums, nil
}

func (c *Inspector) inspectTables(ctx context.Context) (tables []*pogo.Table, err error) {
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
			AND NOT c.relispartition     -- partitions are part of their partitioned table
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

// inspectColumns of every table in one query
func (c *Inspector) inspectColumns(ctx context.Context, tables map[uint32]*pogo.Table, oids []uint32) error {
	const query = `
		SELECT
			a.attrelid                           AS table_oid,
			a.attnum                             AS ordinal,
			a.attname                            AS column_name,
			format_type(a.atttypid, a.atttypmod) AS data_type,
			NOT a.attnotnull                     AS nullable,
			col_description(a.attrelid, a.attnum) AS comment,
			pg_get_expr(ad.adbin, ad.adrelid)    AS default_value,
			a.attidentity                        AS identity,
			a.attgenerated                       AS generated,
			bn.nspname                           AS type_schema,
			bt.typname                           AS type_name,
			t.typcategory = 'A' AND t.typelem <> 0 AS is_array
		FROM pg_attribute a
		JOIN pg_type t ON t.oid = a.atttypid
		-- the element type of arrays, which domains over arrays don't have
		JOIN pg_type bt ON bt.oid = CASE WHEN t.typcategory = 'A' AND t.typelem <> 0 THEN t.typelem ELSE t.oid END
		JOIN pg_namespace bn ON bn.oid = bt.typnamespace
		LEFT JOIN pg_attrdef ad
			ON ad.adrelid = a.attrelid AND ad.adnum = a.attnum
		WHERE a.attrelid = ANY($1::oid[])
			AND a.attnum > 0
			AND a.attisdropped = false
		ORDER BY a.attrelid, a.attnum;
	`
	rows, err := c.db.Query(ctx, query, oids)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var oid uint32
		var column pogo.Column
		var columnType, typeSchema, typeName string
		var isArray bool
		if err := rows.Scan(
			&oid,
			&column.Order,
			&column.Name,
			&columnType,
			&column.Nullable,
			&column.Comment,
			&column.Default,
			&column.Identity,
			&column.Generated,
			&typeSchema,
			&typeName,
			&isArray,
		); err != nil {
			return err
		}
		table := tables[oid]
		column.Type, err = c.convert(columnType, typeSchema, typeName, isArray)
		if err != nil {
			return fmt.Errorf("failed to convert type for column %q.%q: %w", table.Name, column.Name, err)
		}
		table.Columns = append(table.Columns, &column)
	}
	return rows.Err()
}

// inspectKeys finds the primary keys and unique constraints of every table in
// one query
func (c *Inspector) inspectKeys(ctx context.Context, tables map[uint32]*pogo.Table, oids []uint32) error {
	const query = `
		SELECT
			con.conrelid AS table_oid,
			con.contype  AS type,
			con.conname  AS name,
			ARRAY_AGG(a.attname ORDER BY k.pos) AS column_names
		FROM pg_constraint con
		JOIN LATERAL unnest(con.conkey) WITH ORDINALITY AS k(attnum, pos) ON TRUE
		JOIN pg_attribute a
			ON a.attrelid = con.conrelid AND a.attnum = k.attnum
		WHERE con.conrelid = ANY($1::oid[])
			AND con.contype IN ('p', 'u')
		GROUP BY con.conrelid, con.contype, con.conname
		ORDER BY con.conrelid, con.conname;
	`
	rows, err := c.db.Query(ctx, query, oids)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var oid uint32
		var contype byte
		var name string
		var columnNames []string
		if err := rows.Scan(&oid, &contype, &name, &columnNames); err != nil {
			return err
		}
		table := tables[oid]
		columns := lookup(table, columnNames)
		if contype == 'p' {
			table.PrimaryKey = &pogo.PrimaryKey{Name: name, Columns: columns}
			continue
		}
		table.UniqueConstraints = append(table.UniqueConstraints, &pogo.UniqueConstraint{Name: name, Columns: columns})
	}
	return rows.Err()
}

// inspectForeigns finds the foreign keys of every table in one query, once
// every table has its columns, which they reference
func (c *Inspector) inspectForeigns(ctx context.Context, tables map[uint32]*pogo.Table, oids []uint32) error {
	const query = `
		SELECT
			con.conrelid                                                  AS table_oid,
			con.conname                                                   AS name,
			ARRAY_AGG(lc.attname ORDER BY k.pos)                          AS local_columns,
			rc.oid                                                        AS reference_oid,
			ARRAY_AGG(rca.attname ORDER BY k.pos)                         AS reference_columns,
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
		-- unnest the local and referenced columns together, so they stay paired
		JOIN LATERAL unnest(con.conkey, con.confkey) WITH ORDINALITY AS k(local_attnum, ref_attnum, pos) ON TRUE
		JOIN pg_attribute lc  ON lc.attrelid  = c.oid  AND lc.attnum  = k.local_attnum
		JOIN pg_attribute rca ON rca.attrelid = rc.oid AND rca.attnum = k.ref_attnum
		WHERE con.contype = 'f'
			AND con.conrelid = ANY($1::oid[])
			AND con.conparentid = 0 -- skip the constraints cloned onto partitions
		GROUP BY con.conrelid, con.conname, rc.oid, con.confupdtype, con.confdeltype, con.condeferrable, con.condeferred
		ORDER BY con.conrelid, con.conname;
	`
	rows, err := c.db.Query(ctx, query, oids)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var oid, referenceOid uint32
		foreign := &pogo.ForeignKey{}
		var localColumns, referenceColumns []string
		if err := rows.Scan(
			&oid,
			&foreign.Name,
			&localColumns,
			&referenceOid,
			&referenceColumns,
			&foreign.OnUpdate,
			&foreign.OnDelete,
			&foreign.Deferrable,
		); err != nil {
			return err
		}
		table := tables[oid]
		foreign.Columns = lookup(table, localColumns)

		// Tables outside the search path aren't inspected, so their foreign keys
		// are skipped
		referenceTable, ok := tables[referenceOid]
		if !ok {
			c.log.Debug("postgres: skipping foreign key to a table outside the search path", "table", table.Name, "foreign_key", foreign.Name)
			continue
		}
		foreign.Reference = &pogo.ForeignReference{
			Table:   referenceTable,
			Columns: lookup(referenceTable, referenceColumns),
		}
		table.ForeignKeys = append(table.ForeignKeys, foreign)
	}
	return rows.Err()
}

// inspectChecks finds the check constraints of every table in one query
func (c *Inspector) inspectChecks(ctx context.Context, tables map[uint32]*pogo.Table, oids []uint32) error {
	const query = `
    SELECT
      con.conrelid                                AS table_oid,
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
      AND con.conrelid = ANY($1::oid[])
    GROUP BY con.conrelid, con.conname, con.oid, con.connoinherit, con.convalidated
    ORDER BY con.conrelid, con.conname;
	`
	rows, err := c.db.Query(ctx, query, oids)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var oid uint32
		check := &pogo.CheckConstraint{}
		var columnNames []string
		if err := rows.Scan(&oid, &check.Name, &check.Expr, &columnNames, &check.NoInherit, &check.NotValid); err != nil {
			return err
		}
		table := tables[oid]
		check.Columns = lookup(table, columnNames)
		table.CheckConstraints = append(table.CheckConstraints, check)
	}
	return rows.Err()
}

func (c *Inspector) inspectProcedures(ctx context.Context) (procedures []*pogo.Procedure, err error) {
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
		ORDER BY b.schema, b.name, pg_get_function_identity_arguments(b.oid::oid);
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
		params, err := c.unmarshalParams(p.Schema, paramsJSON)
		if err != nil {
			return nil, fmt.Errorf("failed to unmarshal params for procedure %q: %w", p.Name, err)
		}
		p.Params = params
		procedures = append(procedures, &p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return procedures, nil
}

func (c *Inspector) inspectFunctions(ctx context.Context) (fns []*pogo.Function, err error) {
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
		order by b.schema, b.name, pg_get_function_identity_arguments(b.oid::oid);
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
		params, err := c.unmarshalParams(fn.Schema, paramsJSON)
		if err != nil {
			return nil, fmt.Errorf("failed to unmarshal params for function %q: %w", fn.Name, err)
		}
		fn.Params = params

		// Results
		results, err := c.unmarshalResults(fn.Schema, resultsJSON)
		if err != nil {
			return nil, fmt.Errorf("failed to unmarshal results for function %q: %w", fn.Name, err)
		}
		fn.Results = results

		fns = append(fns, &fn)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return fns, nil
}

type param struct {
	Name string
	Type string
	Mode string
}

func (c *Inspector) unmarshalParams(schema string, paramsJSON []byte) ([]*pogo.Param, error) {
	var rawParams []param
	if err := json.Unmarshal(paramsJSON, &rawParams); err != nil {
		return nil, err
	}

	params := make([]*pogo.Param, len(rawParams))
	for i, raw := range rawParams {
		schemaType, err := convert(c.reg, schema, raw.Type)
		if err != nil {
			return nil, fmt.Errorf("failed to convert type for param %q: %w", raw.Name, err)
		}
		params[i] = &pogo.Param{
			Name: raw.Name,
			Type: schemaType,
			Mode: raw.Mode,
		}
	}
	return params, nil
}

type result struct {
	Name string
	Type string
}

func (c *Inspector) unmarshalResults(schema string, resultsJSON []byte) ([]*pogo.Result, error) {
	var rawResults []result
	if err := json.Unmarshal(resultsJSON, &rawResults); err != nil {
		return nil, err
	}

	results := make([]*pogo.Result, len(rawResults))
	for i, raw := range rawResults {
		schemaType, err := convert(c.reg, schema, raw.Type)
		if err != nil {
			return nil, fmt.Errorf("failed to convert type for result %q: %w", raw.Name, err)
		}
		results[i] = &pogo.Result{
			Name: raw.Name,
			Type: schemaType,
		}
	}
	return results, nil
}

func (c *Inspector) inspectComposites(ctx context.Context) (composites []*types.Struct, err error) {
	const query = `
		SELECT
			n.nspname AS schema_name,
			t.typname AS composite_name,
			a.attname AS field_name,
			format_type(a.atttypid, a.atttypmod) AS field_type,
			fn.nspname AS type_schema,
			ft.typname AS type_name,
			fa.typcategory = 'A' AND fa.typelem <> 0 AS is_array
		FROM pg_type t
		JOIN pg_namespace n ON n.oid = t.typnamespace
		JOIN pg_class c ON c.oid = t.typrelid
		JOIN pg_attribute a ON a.attrelid = c.oid
		JOIN pg_type fa ON fa.oid = a.atttypid
		-- the element type of arrays, which domains over arrays don't have
		JOIN pg_type ft ON ft.oid = CASE WHEN fa.typcategory = 'A' AND fa.typelem <> 0 THEN fa.typelem ELSE fa.oid END
		JOIN pg_namespace fn ON fn.oid = ft.typnamespace
		WHERE t.typtype = 'c'
			AND c.relkind = 'c'
			AND a.attnum > 0
			AND NOT a.attisdropped
			AND n.nspname = ANY (current_schemas(false))
		ORDER BY n.nspname, t.typname, a.attnum;
	`

	rows, err := c.db.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	compositeMap := make(map[string]*types.Struct)

	for rows.Next() {
		var compSchema, compName, fieldName, fieldType, typeSchema, typeName string
		var isArray bool
		if err := rows.Scan(&compSchema, &compName, &fieldName, &fieldType, &typeSchema, &typeName, &isArray); err != nil {
			return nil, err
		}

		fullName := compSchema + "." + compName
		composite, ok := compositeMap[fullName]
		if !ok {
			composite = &types.Struct{
				Schema: compSchema,
				Name:   compName,
			}
			compositeMap[fullName] = composite
		}

		schemaType, err := c.convert(fieldType, typeSchema, typeName, isArray)
		if err != nil {
			return nil, fmt.Errorf("failed to convert type for composite %q field %q: %w", fullName, fieldName, err)
		}

		composite.Fields = append(composite.Fields, &types.StructField{
			Name: fieldName,
			Type: schemaType,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	composites = make([]*types.Struct, 0, len(compositeMap))
	for _, composite := range compositeMap {
		composites = append(composites, composite)
		c.reg.Put(composite.Schema, composite.Name, composite)
	}

	sort.Slice(composites, func(i, j int) bool {
		return composites[i].Name < composites[j].Name
	})
	return composites, nil
}

func (c *Inspector) inspectDomains(ctx context.Context) (domains []*pogo.Domain, err error) {
	const query = `
		SELECT
			d.oid::int4 AS oid,
			n.nspname AS schema_name,
			d.typname AS domain_name,
			format_type(d.typbasetype, d.typtypmod) AS base_type,
			bn.nspname AS type_schema,
			bt.typname AS type_name,
			t.typcategory = 'A' AND t.typelem <> 0 AS is_array,
			d.typnotnull AS not_null,
			d.typdefault AS default,
			(
				SELECT array_agg(pg_get_constraintdef(c.oid))
				FROM pg_constraint c
				WHERE c.contypid = d.oid AND c.contype = 'c'
			) AS checks,
			obj_description(d.oid, 'pg_type') AS comment
		FROM pg_type d
		JOIN pg_namespace n ON n.oid = d.typnamespace
		JOIN pg_type t ON t.oid = d.typbasetype
		-- the element type of arrays, which domains over arrays don't have
		JOIN pg_type bt ON bt.oid = CASE WHEN t.typcategory = 'A' AND t.typelem <> 0 THEN t.typelem ELSE t.oid END
		JOIN pg_namespace bn ON bn.oid = bt.typnamespace
		WHERE d.typtype = 'd'
			AND n.nspname = ANY (current_schemas(false))
		ORDER BY d.typname;
	`

	rows, err := c.db.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var domain pogo.Domain
		var domainType, typeSchema, typeName string
		var isArray bool
		var checks []string
		if err := rows.Scan(
			&domain.OID,
			&domain.Schema,
			&domain.Name,
			&domainType,
			&typeSchema,
			&typeName,
			&isArray,
			&domain.NotNull,
			&domain.Default,
			&checks,
			&domain.Comment,
		); err != nil {
			return nil, err
		}
		domain.Type, err = c.convert(domainType, typeSchema, typeName, isArray)
		if err != nil {
			return nil, fmt.Errorf("failed to convert base type for domain %q: %w", domain.Name, err)
		}
		for _, expr := range checks {
			if expr == "" {
				continue
			}
			domain.Checks = append(domain.Checks, &pogo.CheckConstraint{
				Expr: expr,
			})
		}
		domains = append(domains, &domain)
		c.reg.Put(domain.Schema, domain.Name, domain.Type)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return domains, nil
}

// convert a column, field or domain type. format_type qualifies and quotes the
// names of user-defined types depending on the search path, so those are
// converted from their schema and name. Built-in types keep format_type, which
// includes their modifiers (e.g. character varying(255)).
func (c *Inspector) convert(formatted, typeSchema, typeName string, isArray bool) (types.Type, error) {
	if typeSchema == "pg_catalog" {
		return convert(c.reg, typeSchema, formatted)
	}
	if isArray {
		typeName += "[]"
	}
	return convert(c.reg, typeSchema, typeName)
}

// lookup the table's columns by name, skipping names it doesn't have
func lookup(table *pogo.Table, names []string) (columns []*pogo.Column) {
	for _, name := range names {
		if i := slices.IndexFunc(table.Columns, func(column *pogo.Column) bool { return column.Name == name }); i >= 0 {
			columns = append(columns, table.Columns[i])
		}
	}
	return columns
}
