package postgresgo

import (
	"fmt"
	"slices"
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

// PrimaryKey of the table or nil if there isn't one
func (t *Table) PrimaryKey() *Key {
	if t.table.PrimaryKey == nil {
		return nil
	}
	return &Key{t.table, t.table.PrimaryKey.Columns}
}

// Keys are the primary key and unique constraints of the table. Constraints
// on the same columns are only included once.
func (t *Table) Keys() (keys []*Key) {
	if pk := t.PrimaryKey(); pk != nil {
		keys = append(keys, pk)
	}
	for _, unique := range t.table.UniqueConstraints {
		keys = append(keys, &Key{t.table, unique.Columns})
	}
	seen := map[string]bool{}
	return slices.DeleteFunc(keys, func(key *Key) bool {
		method := key.Method()
		if seen[method] {
			return true
		}
		seen[method] = true
		return false
	})
}

// UpsertKeys are the keys that callers set, so they can be upserted by.
// Database-generated keys (e.g. serial ids) are left out, because upserting
// by a made up id doesn't advance the sequence.
func (t *Table) UpsertKeys() []*Key {
	return slices.DeleteFunc(t.Keys(), (*Key).Generated)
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

// Sort is an ORDER BY direction for a column
type Sort struct {
	Method      string // e.g. DescNullsLast
	SQL         string // e.g. DESC NULLS LAST
	Description string // e.g. DESC with NULLs last
}

// Sorts are the ways to order rows by the column. NULLs sort last with ASC and
// first with DESC, so nullable columns can also flip that.
func (c *Column) Sorts() []*Sort {
	if !c.column.Nullable {
		return []*Sort{{"Asc", "ASC", "ASC"}, {"Desc", "DESC", "DESC"}}
	}
	return []*Sort{
		{"Asc", "ASC", "ASC with NULLs last"},
		{"Desc", "DESC", "DESC with NULLs first"},
		{"AscNullsFirst", "ASC NULLS FIRST", "ASC with NULLs first"},
		{"DescNullsLast", "DESC NULLS LAST", "DESC with NULLs last"},
	}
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

// resolve unwraps references to their underlying type
func resolve(t types.Type) (types.Type, error) {
	ref, ok := t.(*types.Ref)
	if !ok {
		return t, nil
	}
	if ref.Type() == nil {
		return nil, fmt.Errorf("unresolved type %s", t)
	}
	return resolve(ref.Type())
}

func toGoType(t types.Type) (*goType, error) {
	t, err := resolve(t)
	if err != nil {
		return nil, err
	}
	switch t := t.(type) {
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

// Key is a set of columns that uniquely identify a row
type Key struct {
	table   *pogo.Table
	columns []*pogo.Column
}

// Method is the suffix of the key's methods (e.g. FindByTeamIDAndName)
func (k *Key) Method() string {
	names := make([]string, len(k.columns))
	for i, column := range k.columns {
		names[i] = gotext.Pascal(column.Name)
	}
	return strings.Join(names, "And")
}

// Params of the key's methods (e.g. teamID int, name string)
func (k *Key) Params() (string, error) {
	params := make([]string, len(k.columns))
	for i, column := range k.columns {
		goType, err := (&Column{k.table, column}).GoType()
		if err != nil {
			return "", err
		}
		params[i] = param(column) + " " + goType
	}
	return strings.Join(params, ", "), nil
}

// Where filters by the key's params (e.g. .TeamID(teamID).Name(name))
func (k *Key) Where() string {
	var where strings.Builder
	for _, column := range k.columns {
		where.WriteString(".")
		where.WriteString(gotext.Pascal(column.Name))
		where.WriteString("(")
		where.WriteString(param(column))
		where.WriteString(")")
	}
	return where.String()
}

// SQLNames are the quoted columns of the key (e.g. "team_id", "name")
func (k *Key) SQLNames() string {
	names := make([]string, len(k.columns))
	for i, column := range k.columns {
		names[i] = strconv.Quote(column.Name)
	}
	return strings.Join(names, ", ")
}

// Positions of the key's columns in the table as a Go slice (e.g. []int{1, 2})
func (k *Key) Positions() string {
	positions := make([]string, len(k.columns))
	for i, column := range k.columns {
		positions[i] = strconv.Itoa(slices.Index(k.table.Columns, column))
	}
	return "[]int{" + strings.Join(positions, ", ") + "}"
}

// Generated is true if the database generates every column in the key, like
// serial and identity columns
func (k *Key) Generated() bool {
	for _, column := range k.columns {
		serial := column.Default != nil && strings.HasPrefix(*column.Default, "nextval(")
		if !serial && column.Identity == 0 && column.Generated == 0 {
			return false
		}
	}
	return true
}

// param is the name of a key column's parameter, which can't shadow the other
// identifiers in the key's methods
func param(column *pogo.Column) string {
	name := gotext.Camel(column.Name)
	switch name {
	case "ctx", "db", "input", "t":
		return name + "Value"
	}
	return name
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
