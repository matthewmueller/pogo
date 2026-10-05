package pogo

import (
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

	if len(s.Composites) > 0 {
		sb.WriteString("\n-- composite types\n")
		for _, comp := range s.Composites {
			if comp.Unresolved() {
				sb.WriteString("-- unresolved: ")
				sb.WriteString(comp.Identifier())
				sb.WriteString(";\n")
				continue
			}
			sb.WriteString(comp.String())
			sb.WriteString(";\n")
		}
	}

	if len(s.Domains) > 0 {
		sb.WriteString("\n-- domains\n")
		for _, domain := range s.Domains {
			if domain.Unresolved() {
				sb.WriteString("-- unresolved: ")
				sb.WriteString(domain.Identifier())
				sb.WriteString(";\n")
				continue
			}
			sb.WriteString(domain.String())
			sb.WriteString(";\n")
		}
	}

	if len(s.Procedures) > 0 {
		sb.WriteString("\n-- procedures\n")
		for _, procedure := range s.Procedures {
			if procedure.Unresolved() {
				sb.WriteString("-- unresolved: ")
				sb.WriteString(procedure.Identifier())
				sb.WriteString(";\n")
				continue
			}
			sb.WriteString(procedure.String())
			sb.WriteString(";\n")
		}
	}

	if len(s.Functions) > 0 {
		sb.WriteString("\n-- functions\n")
		for _, function := range s.Functions {
			if function.Unresolved() {
				sb.WriteString("-- unresolved: ")
				sb.WriteString(function.Identifier())
				sb.WriteString(";\n")
				continue
			}
			sb.WriteString(function.String())
			sb.WriteString(";\n")
		}
	}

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
	if types.Unresolved(d.Type) {
		return true
	}
	for _, check := range d.Checks {
		if check.Unresolved() {
			return true
		}
	}
	return false
}

func (d *Domain) Identifier() string {
	if d.Schema != "" {
		return d.Schema + "." + d.Name
	}
	return d.Name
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
	for _, column := range t.Columns {
		if column.Unresolved() {
			return true
		}
	}
	if t.PrimaryKey != nil && t.PrimaryKey.Unresolved() {
		return true
	}
	for _, unique := range t.UniqueConstraints {
		if unique.Unresolved() {
			return true
		}
	}
	for _, foreign := range t.ForeignKeys {
		if foreign.Unresolved() {
			return true
		}
	}
	for _, check := range t.CheckConstraints {
		if check.Unresolved() {
			return true
		}
	}
	return false
}

func (t *Table) Identifier() string {
	if t.Schema != "" {
		return t.Schema + "." + t.Name
	}
	return t.Name
}

func (t *Table) String() string {
	var sb strings.Builder
	if t.Comment != nil {
		sb.WriteString("-- ")
		sb.WriteString(*t.Comment)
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
		sb.WriteString(*c.Comment)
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
	for _, column := range p.Columns {
		if column.Unresolved() {
			return true
		}
	}
	return false
}

func (p *PrimaryKey) String() string {
	var sb strings.Builder
	sb.WriteString("constraint ")
	sb.WriteString(p.Name)
	sb.WriteString(" primary key(")
	for i, column := range p.Columns {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(column.Name)
	}
	sb.WriteString(")")
	return sb.String()
}

// UniqueConstraint constraint
type UniqueConstraint struct {
	Name    string    `json:"name,omitzero"`
	Columns []*Column `json:"columns,omitzero"`
}

func (u *UniqueConstraint) Unresolved() bool {
	for _, column := range u.Columns {
		if column.Unresolved() {
			return true
		}
	}
	return false
}

func (u *UniqueConstraint) String() string {
	var sb strings.Builder
	sb.WriteString("constraint ")
	sb.WriteString(u.Name)
	sb.WriteString(" unique(")
	for i, column := range u.Columns {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(column.Name)
	}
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
	for _, column := range f.Columns {
		if column.Unresolved() {
			return true
		}
	}
	if f.Reference == nil {
		return true
	}
	if f.Reference.Unresolved() {
		return true
	}
	return false
}

func (f *ForeignKey) String() string {
	var sb strings.Builder
	sb.WriteString("constraint ")
	sb.WriteString(f.Name)
	sb.WriteString(" foreign key(")
	for i, column := range f.Columns {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(column.Name)
	}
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
	for _, column := range r.Columns {
		if column.Unresolved() {
			return true
		}
	}
	return false
}

func (r *ForeignReference) String() string {
	var sb strings.Builder
	if r.Table.Schema != "" {
		sb.WriteString(r.Table.Schema)
		sb.WriteString(".")
	}
	sb.WriteString(r.Table.Name)
	sb.WriteString("(")
	for i, column := range r.Columns {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(column.Name)
	}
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
	for _, column := range c.Columns {
		if column.Unresolved() {
			return true
		}
	}
	return false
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
	for _, param := range p.Params {
		if param.Unresolved() {
			return true
		}
	}
	return false
}

func (p *Procedure) Identifier() string {
	if p.Schema != "" {
		return p.Schema + "." + p.Name
	}
	return p.Name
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
	for _, param := range f.Params {
		if param.Unresolved() {
			return true
		}
	}
	for _, result := range f.Results {
		if result.Unresolved() {
			return true
		}
	}
	return false
}

func (f *Function) Identifier() string {
	if f.Schema != "" {
		return f.Schema + "." + f.Name
	}
	return f.Name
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
