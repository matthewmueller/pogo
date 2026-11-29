package pogo

import (
	"slices"
	"strings"

	"github.com/matthewmueller/pogo/types"
)

type Catalog struct {
	Enums      []*types.Enum   `json:"enums,omitzero"`
	Composites []*types.Struct `json:"composites,omitzero"`
	Tables     []*Table        `json:"tables,omitzero"`
	Procedures []*Procedure    `json:"procedures,omitzero"`
	Functions  []*Function     `json:"functions,omitzero"`
	Domains    []*Domain       `json:"domains,omitzero"`
}

func (s *Catalog) String() string {
	var sb strings.Builder

	if len(s.Enums) > 0 {
		sb.WriteString("-- enums\n")
		for _, enum := range s.Enums {
			sb.WriteString(enum.String())
			sb.WriteString(";\n")
		}
	}

	writeSection(&sb, "composite types", s.Composites)
	writeSection(&sb, "domains", s.Domains)
	writeSection(&sb, "procedures", s.Procedures)
	writeSection(&sb, "functions", s.Functions)

	if len(s.Tables) > 0 {
		sb.WriteString("\n-- tables")
		for _, table := range s.Tables {
			if table.Unresolved() {
				sb.WriteString("-- unresolved: ")
				sb.WriteString(table.Identifier())
				sb.WriteString(";\n")
				continue
			}
			sb.WriteString("\n")
			sb.WriteString(table.String())
			sb.WriteString(";\n")
		}
	}

	return sb.String()
}

type definition interface {
	Unresolved() bool
	Identifier() string
	String() string
}

// writeSection writes one definition per line under a "-- <name>" header.
func writeSection[D definition](sb *strings.Builder, name string, defs []D) {
	if len(defs) == 0 {
		return
	}
	sb.WriteString("\n-- " + name + "\n")
	for _, def := range defs {
		if def.Unresolved() {
			sb.WriteString("-- unresolved: " + def.Identifier() + ";\n")
			continue
		}
		sb.WriteString(def.String() + ";\n")
	}
}

// qualify prefixes name with its schema, if any.
func qualify(schema, name string) string {
	if schema != "" {
		return schema + "." + name
	}
	return name
}

// columnNames joins the column names with ", ".
func columnNames(columns []*Column) string {
	names := make([]string, len(columns))
	for i, column := range columns {
		names[i] = column.Name
	}
	return strings.Join(names, ", ")
}

// Domain types
type Domain struct {
	OID     uint32             `json:"oid,omitzero"`
	Schema  string             `json:"schema,omitzero"`
	Name    string             `json:"name,omitzero"`
	Type    types.Type         `json:"base_type,omitzero"`
	NotNull bool               `json:"not_null,omitzero"`
	Default *string            `json:"default,omitzero"`
	Checks  []*CheckConstraint `json:"checks,omitzero"`
	Comment *string            `json:"comment,omitzero"`
}

func (d *Domain) Unresolved() bool {
	return types.Unresolved(d.Type) || slices.ContainsFunc(d.Checks, (*CheckConstraint).Unresolved)
}

func (d *Domain) Identifier() string {
	return qualify(d.Schema, d.Name)
}

func (d *Domain) String() string {
	var sb strings.Builder
	sb.WriteString("create domain ")
	sb.WriteString(d.Identifier())
	sb.WriteString(" as ")
	sb.WriteString(d.Type.String())

	if d.Default != nil && *d.Default != "" {
		sb.WriteString(" default ")
		sb.WriteString(*d.Default)
	}
	if d.NotNull {
		sb.WriteString(" not null")
	}
	for _, c := range d.Checks {
		sb.WriteString(" ")
		sb.WriteString(c.String())
	}
	return sb.String()
}

// Table struct
type Table struct {
	OID     uint32    `json:"oid,omitzero"`
	Schema  string    `json:"schema,omitzero"`
	Name    string    `json:"name,omitzero"`
	Comment *string   `json:"comment,omitzero"`
	Columns []*Column `json:"columns,omitzero"`

	// constraints
	PrimaryKey        *PrimaryKey         `json:"primary_key,omitzero"`
	UniqueConstraints []*UniqueConstraint `json:"unique_contraints,omitzero"`
	ForeignKeys       []*ForeignKey       `json:"foreign_keys,omitzero"`
	CheckConstraints  []*CheckConstraint  `json:"check_constraints,omitzero"`
}

func (t *Table) Unresolved() bool {
	return slices.ContainsFunc(t.Columns, (*Column).Unresolved) ||
		(t.PrimaryKey != nil && t.PrimaryKey.Unresolved()) ||
		slices.ContainsFunc(t.UniqueConstraints, (*UniqueConstraint).Unresolved) ||
		slices.ContainsFunc(t.ForeignKeys, (*ForeignKey).Unresolved) ||
		slices.ContainsFunc(t.CheckConstraints, (*CheckConstraint).Unresolved)
}

func (t *Table) Identifier() string {
	return qualify(t.Schema, t.Name)
}

func (t *Table) String() string {
	var sb strings.Builder
	if t.Comment != nil {
		sb.WriteString("-- ")
		sb.WriteString(strings.ReplaceAll(*t.Comment, "\n", "\n-- "))
		sb.WriteString("\n")
	}
	sb.WriteString("create table ")
	sb.WriteString(t.Identifier())
	sb.WriteString(" (\n")

	// Add the columns
	for i, column := range t.Columns {
		if i > 0 {
			sb.WriteString(",\n")
		}
		sb.WriteString("  ")
		sb.WriteString(column.String())
	}

	// Add the primary key
	if t.PrimaryKey != nil {
		sb.WriteString(",\n  ")
		sb.WriteString(t.PrimaryKey.String())
	}

	// Add any unique constraints
	for _, unique := range t.UniqueConstraints {
		sb.WriteString(",\n  ")
		sb.WriteString(unique.String())
	}

	// Add any check constraints
	for _, check := range t.CheckConstraints {
		sb.WriteString(",\n  ")
		sb.WriteString(check.String())
	}

	// Add any foreign keys
	for _, foreign := range t.ForeignKeys {
		sb.WriteString(",\n  ")
		sb.WriteString(foreign.String())
	}

	sb.WriteString("\n)")
	return sb.String()
}

// Column struct
type Column struct {
	Order     int        `json:"order,omitzero"`
	Name      string     `json:"name,omitzero"`
	Type      types.Type `json:"type,omitzero"`
	Nullable  bool       `json:"nullable,omitzero"`
	Comment   *string    `json:"comment,omitzero"`
	Default   *string    `json:"default,omitzero"`
	Identity  byte       `json:"identity,omitzero"`
	Generated byte       `json:"generated,omitzero"`
}

func (c *Column) Unresolved() bool {
	return types.Unresolved(c.Type)
}

func (c *Column) String() string {
	var sb strings.Builder

	if c.Comment != nil {
		sb.WriteString("-- ")
		sb.WriteString(strings.ReplaceAll(*c.Comment, "\n", "\n  -- "))
		sb.WriteString("\n  ")
	}

	sb.WriteString(c.Name)
	sb.WriteString(" ")
	sb.WriteString(c.Type.String())

	if !c.Nullable {
		sb.WriteString(" not null")
	}
	if c.Default != nil {
		sb.WriteString(" default ")
		sb.WriteString(*c.Default)
	}
	return sb.String()
}

// PrimaryKey key
type PrimaryKey struct {
	Name    string    `json:"name,omitzero"`
	Columns []*Column `json:"columns,omitzero"`
}

func (p *PrimaryKey) Unresolved() bool {
	return slices.ContainsFunc(p.Columns, (*Column).Unresolved)
}

func (p *PrimaryKey) String() string {
	var sb strings.Builder
	sb.WriteString("constraint ")
	sb.WriteString(p.Name)
	sb.WriteString(" primary key(")
	sb.WriteString(columnNames(p.Columns))
	sb.WriteString(")")
	return sb.String()
}

// UniqueConstraint constraint
type UniqueConstraint struct {
	Name    string    `json:"name,omitzero"`
	Columns []*Column `json:"columns,omitzero"`
}

func (u *UniqueConstraint) Unresolved() bool {
	return slices.ContainsFunc(u.Columns, (*Column).Unresolved)
}

func (u *UniqueConstraint) String() string {
	var sb strings.Builder
	sb.WriteString("constraint ")
	sb.WriteString(u.Name)
	sb.WriteString(" unique(")
	sb.WriteString(columnNames(u.Columns))
	sb.WriteString(")")
	return sb.String()
}

type ForeignKey struct {
	Name       string            `json:"name,omitzero"`
	Columns    []*Column         `json:"columns,omitzero"`
	Reference  *ForeignReference `json:"reference,omitzero"`
	OnDelete   *string           `json:"on_delete,omitzero"`
	OnUpdate   *string           `json:"on_update,omitzero"`
	Deferrable *string           `json:"deferrable,omitzero"`
}

func (f *ForeignKey) Unresolved() bool {
	return slices.ContainsFunc(f.Columns, (*Column).Unresolved) || f.Reference == nil || f.Reference.Unresolved()
}

func (f *ForeignKey) String() string {
	var sb strings.Builder
	sb.WriteString("constraint ")
	sb.WriteString(f.Name)
	sb.WriteString(" foreign key(")
	sb.WriteString(columnNames(f.Columns))
	sb.WriteString(") references ")
	sb.WriteString(f.Reference.String())
	if f.OnDelete != nil {
		sb.WriteString(" on delete ")
		sb.WriteString(strings.ToLower(*f.OnDelete))
	}
	if f.OnUpdate != nil {
		sb.WriteString(" on update ")
		sb.WriteString(strings.ToLower(*f.OnUpdate))
	}
	if f.Deferrable != nil {
		sb.WriteString(" ")
		sb.WriteString(strings.ToLower(*f.Deferrable))
	}
	return sb.String()
}

type ForeignReference struct {
	Table   *Table    `json:"table,omitzero"`
	Columns []*Column `json:"columns,omitzero"`
}

func (r *ForeignReference) Unresolved() bool {
	return slices.ContainsFunc(r.Columns, (*Column).Unresolved)
}

func (r *ForeignReference) String() string {
	var sb strings.Builder
	sb.WriteString(r.Table.Identifier())
	sb.WriteString("(")
	sb.WriteString(columnNames(r.Columns))
	sb.WriteString(")")
	return sb.String()
}

type CheckConstraint struct {
	Name      string    `json:"name,omitzero"`
	Expr      string    `json:"expr,omitzero"`
	Columns   []*Column `json:"columns,omitzero"`
	NoInherit bool      `json:"no_inherit,omitzero"`
	NotValid  bool      `json:"not_valid,omitzero"`
}

func (c *CheckConstraint) Unresolved() bool {
	return slices.ContainsFunc(c.Columns, (*Column).Unresolved)
}

func (c *CheckConstraint) String() string {
	var sb strings.Builder
	if c.Name != "" {
		sb.WriteString("constraint ")
		sb.WriteString(c.Name)
		sb.WriteString(" ")
	}
	sb.WriteString("check (")
	sb.WriteString(c.Expr)
	sb.WriteString(")")
	if c.NoInherit {
		sb.WriteString(" no inherit")
	}
	if c.NotValid {
		sb.WriteString(" not valid")
	}
	return sb.String()
}

// - procedures,
// - functions
// - composite types
// - views
// - indexes
// - domains: CREATE DOMAIN email AS text CHECK (VALUE ~* '^[^@]+@[^@]+$')
// - exclusions: EXCLUDE USING gist (daterange(start_at, end_at) WITH &&)
// - sequences
// - extensions

type Param struct {
	Name string     `json:"name,omitzero"` // may be empty
	Mode string     `json:"mode,omitzero"` // in, out, inout, variadic, table (PG uses i/o/b/v/t letters; we normalize)
	Type types.Type `json:"type,omitzero"` // regtype text, e.g. "text", "integer", "uuid"
}

func (p *Param) Unresolved() bool {
	return types.Unresolved(p.Type)
}

func (p *Param) String() string {
	var sb strings.Builder
	if p.Mode != "" && p.Mode != "in" {
		sb.WriteString(p.Mode)
		sb.WriteString(" ")
	}
	if p.Name != "" {
		sb.WriteString(p.Name)
		sb.WriteString(" ")
	}
	sb.WriteString(p.Type.String())
	return sb.String()
}

type Procedure struct {
	OID      uint32   `json:"oid,omitzero"`
	Schema   string   `json:"schema,omitzero"`
	Name     string   `json:"name,omitzero"`
	Language string   `json:"language,omitzero"`
	Params   []*Param `json:"params,omitzero"`
	Comment  *string  `json:"comment,omitzero"`
}

func (p *Procedure) Unresolved() bool {
	return slices.ContainsFunc(p.Params, (*Param).Unresolved)
}

func (p *Procedure) Identifier() string {
	return qualify(p.Schema, p.Name)
}

func (p *Procedure) String() string {
	var sb strings.Builder
	sb.WriteString("create procedure ")
	sb.WriteString(p.Identifier())
	sb.WriteString("(")
	for i, param := range p.Params {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(param.String())
	}
	sb.WriteString(")")
	sb.WriteString(" language ")
	sb.WriteString(p.Language)
	return sb.String()
}

type Result struct {
	Name string     `json:"name,omitzero"` // may be empty
	Type types.Type `json:"type,omitzero"` // regtype text, e.g. "text", "integer", "uuid", array of types
}

func (r *Result) Unresolved() bool {
	return types.Unresolved(r.Type)
}

func (r *Result) String() string {
	sb := new(strings.Builder)
	if r.Name != "" {
		sb.WriteString(r.Name)
		sb.WriteString(" ")
	}
	sb.WriteString(r.Type.String())
	return sb.String()
}

type Function struct {
	OID      uint32    `json:"oid,omitzero"`
	Schema   string    `json:"schema,omitzero"`
	Name     string    `json:"name,omitzero"`
	Language string    `json:"language,omitzero"`
	Params   []*Param  `json:"params,omitzero"`
	Results  []*Result `json:"results,omitzero"`
	IsSet    bool      `json:"is_set,omitzero"`
	Comment  *string   `json:"comment,omitzero"`
}

func (f *Function) Unresolved() bool {
	return slices.ContainsFunc(f.Params, (*Param).Unresolved) || slices.ContainsFunc(f.Results, (*Result).Unresolved)
}

func (f *Function) Identifier() string {
	return qualify(f.Schema, f.Name)
}

func (f *Function) String() string {
	var sb strings.Builder
	sb.WriteString("create function ")
	sb.WriteString(f.Identifier())
	sb.WriteString("(")
	for i, param := range f.Params {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(param.String())
	}
	sb.WriteString(")")
	if len(f.Results) == 1 {
		sb.WriteString(" returns ")
		sb.WriteString(f.Results[0].String())
	} else if len(f.Results) > 1 {
		sb.WriteString(" returns table (")
		for i, result := range f.Results {
			if i > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(result.String())
		}
		sb.WriteString(")")
	}
	if f.IsSet {
		sb.WriteString(" setof")
	}
	sb.WriteString(" language ")
	sb.WriteString(f.Language)
	return sb.String()
}
