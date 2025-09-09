package pogo

import (
	"go/types"
	"strings"
)

type Schema struct {
	Enums  []*Enum  `json:"enums,omitzero"`
	Tables []*Table `json:"tables,omitzero"`
}

func (s *Schema) String() string {
	var sb strings.Builder
	for _, enum := range s.Enums {
		sb.WriteString(enum.String())
		sb.WriteString(";\n")
	}
	for _, table := range s.Tables {
		sb.WriteString("\n")
		sb.WriteString(table.String())
		sb.WriteString(";\n")
	}
	return sb.String()
}

// Enum data type
type Enum struct {
	Schema string   `json:"schema,omitzero"`
	Name   string   `json:"name,omitzero"`
	Values []string `json:"values,omitzero"`
}

func (e *Enum) String() string {
	var sb strings.Builder
	sb.WriteString("create type")
	if e.Schema != "" {
		sb.WriteString(" ")
		sb.WriteString(e.Schema)
		sb.WriteString(".")
	}
	sb.WriteString(e.Name)
	sb.WriteString(" as enum (")
	for i, v := range e.Values {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString("'")
		sb.WriteString(v)
		sb.WriteString("'")
	}
	sb.WriteString(")")
	return sb.String()
}

// Table struct
type Table struct {
	Schema  string    `json:"schema,omitzero"`
	Name    string    `json:"name,omitzero"`
	Columns []*Column `json:"columns,omitzero"`

	// constraints
	// Primary  *Primary
	// Foreigns Foreigns
	// Uniques  Uniques
}

func (t *Table) String() string {
	var sb strings.Builder
	sb.WriteString("create table")
	if t.Schema != "" {
		sb.WriteString(" ")
		sb.WriteString(t.Schema)
		sb.WriteString(".")
	}
	sb.WriteString(t.Name)
	sb.WriteString(" (\n")
	for i, column := range t.Columns {
		if i > 0 {
			sb.WriteString(",\n")
		}
		sb.WriteString("  ")
		sb.WriteString(column.String())
	}
	sb.WriteString("\n)")
	return sb.String()
}

// Column struct
type Column struct {
	Name     string     `json:"name,omitzero"`
	Type     types.Type `json:"type,omitzero"`
	Nullable bool       `json:"nullable,omitzero"`
	Comment  *string    `json:"comment,omitzero"`
	Default  *string    `json:"default,omitzero"`
}

func (c *Column) String() string {
	var sb strings.Builder
	sb.WriteString(c.Name + " " + c.Type.String())
	if !c.Nullable {
		sb.WriteString(" not null")
	}
	if c.Default != nil {
		sb.WriteString(" default " + *c.Default)
	}
	// TODO: handle comment
	return sb.String()
}
