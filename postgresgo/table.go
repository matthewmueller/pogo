package postgresgo

import (
	"slices"
	"strconv"
	"strings"

	"github.com/matthewmueller/gotext"
	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/types"
	"github.com/matthewmueller/text"
)

// Table is a database table
type Table struct {
	table    *pogo.Table
	Includes []*Include // what rows can include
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

// Backticked is the name of the table in backticks for docs (e.g. `blogs`)
func (t *Table) Backticked() string {
	return backtick(t.table.Name)
}

// CamelPlural is the plural camel case name used for row slices
// (e.g. standups_teammates => standupTeammates)
func (t *Table) CamelPlural() string {
	return gotext.Camel(t.Plural())
}

// SQLName is the quoted name of the table. It's not schema-qualified so the
// search_path decides the schema at runtime (e.g. "blogs")
func (t *Table) SQLName() string {
	return strconv.Quote(t.table.Name)
}

// Comment on the table in the database, split into lines
func (t *Table) Comment() []string {
	return lines(t.table.Comment)
}

// Columns of the table in ordinal order
func (t *Table) Columns() []*Column {
	columns := make([]*Column, len(t.table.Columns))
	for i, column := range t.table.Columns {
		columns[i] = &Column{t.table, column}
	}
	return columns
}

// Select is the list of columns to read into the row (e.g. "id", "name").
// Columns without a Go type are read as text.
func (t *Table) Select() string {
	columns := t.Columns()
	selects := make([]string, len(columns))
	for i, column := range columns {
		selects[i] = column.SQLName()
		switch {
		case column.Fallback():
			selects[i] += "::text"
		case column.Cast() != "":
			// pgx can read text[] into an enum slice, but not the enum array
			selects[i] += "::text[]"
		}
	}
	return strings.Join(selects, ", ")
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

// lines of a comment, without blank lines around it
func lines(comment *string) []string {
	if comment == nil || strings.TrimSpace(*comment) == "" {
		return nil
	}
	return strings.Split(strings.TrimSpace(*comment), "\n")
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

// Comment on the column in the database, split into lines
func (c *Column) Comment() []string {
	return lines(c.column.Comment)
}

// Pascal case name of the column
func (c *Column) Pascal() string {
	return gotext.Pascal(c.column.Name)
}

// Qualified is the column's name with its table's (e.g. teammates.team_id)
func (c *Column) Qualified() string {
	return c.table.Name + "." + c.column.Name
}

// Backticked is the name of the column in backticks for docs (e.g. `team_id`)
func (c *Column) Backticked() string {
	return backtick(c.column.Name)
}

// SQLName is the quoted name of the column (e.g. "team_id")
func (c *Column) SQLName() string {
	return strconv.Quote(c.column.Name)
}

// Nullable is true if the column can be NULL
func (c *Column) Nullable() bool {
	return c.column.Nullable
}

// Ref is a pointer to the column's value in the row variable, which is nil
// when the value is NULL (e.g. &team.ID or team.Email)
func (c *Column) Ref(row string) string {
	if c.column.Nullable {
		return row + "." + c.Pascal()
	}
	return "&" + row + "." + c.Pascal()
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
	// the database may not be able to order types without a Go type
	if c.Fallback() {
		return nil
	}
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

// JSON key of the column. It's not a Go identifier, so it uses text instead
// of gotext, which renames keywords (e.g. type => _type).
func (c *Column) JSON() string {
	return strings.ToLower(text.Snake(c.column.Name))
}

// Cast is what the column's params need to be cast to, because pgx can't
// encode them as is. Enum arrays are sent as text[] and cast to the enum array.
func (c *Column) Cast() string {
	if array, ok := resolve(c.column.Type).(*types.Array); ok {
		if enum, ok := resolve(array.Inner).(*types.Enum); ok {
			return enumArrayCast(enum)
		}
	}
	return ""
}

// enumArrayCast casts a text[] param to an array of the enum. pgx can't encode
// arrays of custom types.
func enumArrayCast(enum *types.Enum) string {
	return "::text[]::" + strconv.Quote(enum.Name) + "[]"
}

// Type is the Go type of the column, which is a pointer if nullable
func (c *Column) Type() string {
	if c.column.Nullable {
		return "*" + c.GoType()
	}
	return c.GoType()
}

// GoType is the Go type of the column's values, ignoring nullability
func (c *Column) GoType() string {
	return c.goType().name
}

// InputType is the type that inputs and filters take for the column. JSON
// columns take any value, which is marshaled to JSON.
func (c *Column) InputType() string {
	if _, ok := resolve(c.column.Type).(*types.JSON); ok {
		return "any"
	}
	return c.GoType()
}

// TypeName is the name of the column's database type (e.g. public.point)
func (c *Column) TypeName() string {
	// composite types print as their definition
	if t, ok := resolve(c.column.Type).(*types.Struct); ok {
		return t.Identifier()
	}
	return c.column.Type.String()
}

// Fallback is true if the column's type doesn't map to a Go type, so it's read
// and written as text
func (c *Column) Fallback() bool {
	_, ok := toGoType(c.column.Type)
	return !ok
}

// goType is a Go type along with the import path it needs
type goType struct {
	name       string
	importPath string
}

func (c *Column) goType() *goType {
	goType, _ := toGoType(c.column.Type)
	return goType
}

// resolve unwraps resolved references to their type. Unresolved references
// are returned as is.
func resolve(t types.Type) types.Type {
	if ref, ok := t.(*types.Ref); ok && ref.Type() != nil {
		return resolve(ref.Type())
	}
	return t
}

// toGoType maps the type to a Go type. Types without one fall back to string,
// which pgx can write as text, and they're read as text too (see Table.Select).
func toGoType(t types.Type) (*goType, bool) {
	switch t := resolve(t).(type) {
	case *types.Bool:
		return &goType{name: "bool"}, true
	case *types.Int16, *types.Int32:
		return &goType{name: "int"}, true
	case *types.Int64:
		return &goType{name: "int64"}, true
	case *types.Float32:
		return &goType{name: "float32"}, true
	case *types.Float64, *types.Decimal:
		return &goType{name: "float64"}, true
	case *types.String, *types.UUID, *types.XML, *types.Time:
		return &goType{name: "string"}, true
	case *types.Date, *types.Timestamp:
		return &goType{name: "time.Time", importPath: "time"}, true
	case *types.JSON:
		return &goType{name: "json.RawMessage", importPath: "encoding/json"}, true
	case *types.Bytes:
		return &goType{name: "[]byte"}, true
	case *types.Array:
		inner, ok := toGoType(t.Inner)
		if !ok {
			return &goType{name: "string"}, false
		}
		return &goType{name: "[]" + inner.name, importPath: inner.importPath}, true
	case *types.Enum:
		return &goType{name: gotext.Pascal(t.Name)}, true
	default:
		return &goType{name: "string"}, false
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
func (k *Key) Params() string {
	params := make([]string, len(k.columns))
	for i, column := range k.columns {
		params[i] = param(column) + " " + (&Column{k.table, column}).InputType()
	}
	return strings.Join(params, ", ")
}

// Args are the names of the key's params (e.g. teamID, name)
func (k *Key) Args() string {
	args := make([]string, len(k.columns))
	for i, column := range k.columns {
		args[i] = param(column)
	}
	return strings.Join(args, ", ")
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

// Backticked are the names of the key's columns in backticks for docs (e.g. `team_id` and `name`)
func (k *Key) Backticked() string {
	names := make([]string, len(k.columns))
	for i, column := range k.columns {
		names[i] = backtick(column.Name)
	}
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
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
	case "ctx", "db", "input", "t", "conds":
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
