package postgresgo

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/matthewmueller/gotext"
	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/types"
)

// Table is a database table
type Table struct {
	table *pogo.Table
}

// Pascal is the singular pascal case name used for the row type
// (e.g. standups_teammates => StandupTeammate)
func (t *Table) Pascal() string {
	return eachSegment(t.table.Name, gotext.Singular)
}

// Plural is the plural pascal case name used for the table value
// (e.g. standups_teammates => StandupTeammates)
func (t *Table) Plural() string {
	return gotext.Plural(t.Pascal())
}

// Camel is the singular camel case name used for row variables
// (e.g. standups_teammates => standupTeammate)
func (t *Table) Camel() string {
	return gotext.Camel(t.Pascal())
}

// SQLName is the quoted name of the table. It's not schema-qualified so the
// search_path decides the schema at runtime (e.g. "blogs")
func (t *Table) SQLName() string {
	return strconv.Quote(t.table.Name)
}

// Columns of the table in ordinal order
func (t *Table) Columns() []*Column {
	columns := make([]*Column, len(t.table.Columns))
	for i, column := range t.table.Columns {
		columns[i] = &Column{t.table, column}
	}
	return columns
}

// Select is the list of quoted columns (e.g. "id", "name")
func (t *Table) Select() string {
	columns := make([]string, len(t.table.Columns))
	for i, column := range t.table.Columns {
		columns[i] = strconv.Quote(column.Name)
	}
	return strings.Join(columns, ", ")
}

// Scan is the list of pointers to the row's fields for scanning
// (e.g. &team.ID, &team.Name)
func (t *Table) Scan(row string) string {
	fields := make([]string, len(t.table.Columns))
	for i, column := range t.table.Columns {
		fields[i] = "&" + row + "." + gotext.Pascal(column.Name)
	}
	return strings.Join(fields, ", ")
}

// eachSegment applies fn to each snake case segment of the name, so
// standups_teammates becomes StandupTeammate with gotext.Singular
func eachSegment(name string, fn func(...string) string) string {
	segments := strings.Split(gotext.Snake(name), "_")
	for i, segment := range segments {
		segments[i] = gotext.Pascal(fn(segment))
	}
	return strings.Join(segments, "")
}

// Column is a table column
type Column struct {
	table  *pogo.Table
	column *pogo.Column
}

// Name of the column in the database
func (c *Column) Name() string {
	return c.column.Name
}

// Pascal case name of the column
func (c *Column) Pascal() string {
	return gotext.Pascal(c.column.Name)
}

// SQLName is the quoted name of the column (e.g. "team_id")
func (c *Column) SQLName() string {
	return strconv.Quote(c.column.Name)
}

// Nullable is true if the column can be NULL
func (c *Column) Nullable() bool {
	return c.column.Nullable
}

// JSON key of the column
func (c *Column) JSON() string {
	return gotext.Snake(c.column.Name)
}

// Type is the Go type of the column, which is a pointer if nullable
func (c *Column) Type() (string, error) {
	goType, err := c.GoType()
	if err != nil {
		return "", err
	}
	if c.column.Nullable {
		return "*" + goType, nil
	}
	return goType, nil
}

// GoType is the Go type of the column's values, ignoring nullability
func (c *Column) GoType() (string, error) {
	goType, err := c.goType()
	if err != nil {
		return "", err
	}
	return goType.name, nil
}

// goType is a Go type along with the import path it needs
type goType struct {
	name       string
	importPath string
}

func (c *Column) goType() (*goType, error) {
	goType, err := toGoType(c.column.Type)
	if err != nil {
		return nil, fmt.Errorf("postgresgo: unable to generate column %s.%s: %w", c.table.Name, c.column.Name, err)
	}
	return goType, nil
}

func toGoType(t types.Type) (*goType, error) {
	switch t := t.(type) {
	case *types.Ref:
		if t.Type() == nil {
			return nil, fmt.Errorf("unresolved type %s", t)
		}
		return toGoType(t.Type())
	case *types.Bool:
		return &goType{name: "bool"}, nil
	case *types.Int16, *types.Int32:
		return &goType{name: "int"}, nil
	case *types.Int64:
		return &goType{name: "int64"}, nil
	case *types.Float32, *types.Float64, *types.Decimal:
		return &goType{name: "float64"}, nil
	case *types.String, *types.UUID, *types.XML, *types.Time:
		return &goType{name: "string"}, nil
	case *types.Date, *types.Timestamp:
		return &goType{name: "time.Time", importPath: "time"}, nil
	case *types.JSON:
		return &goType{name: "json.RawMessage", importPath: "encoding/json"}, nil
	case *types.Bytes:
		return &goType{name: "[]byte"}, nil
	case *types.Array:
		inner, err := toGoType(t.Inner)
		if err != nil {
			return nil, err
		}
		return &goType{name: "[]" + inner.name, importPath: inner.importPath}, nil
	case *types.Enum:
		return &goType{name: gotext.Pascal(t.Name)}, nil
	default:
		return nil, fmt.Errorf("unsupported type %s", t)
	}
}

// Enum is a database enum type
type Enum struct {
	enum *types.Enum
}

// Name of the enum in the database
func (e *Enum) Name() string {
	return e.enum.Name
}

// Pascal case name of the enum
func (e *Enum) Pascal() string {
	return gotext.Pascal(e.enum.Name)
}

// Values of the enum
func (e *Enum) Values() []*EnumValue {
	values := make([]*EnumValue, len(e.enum.Values))
	for i, value := range e.enum.Values {
		values[i] = &EnumValue{value}
	}
	return values
}

// EnumValue is a value of an enum
type EnumValue struct {
	Label string
}

// Pascal case name of the value
func (v *EnumValue) Pascal() string {
	return gotext.Pascal(v.Label)
}
