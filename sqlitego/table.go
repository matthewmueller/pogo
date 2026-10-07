package sqlitego

import (
	"go/token"
	gotypes "go/types"
	"path"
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
	root     string     // name of the root package, which has the rows
	Includes []*Include // what rows can include
}

// Package is the name of the table's package, which is the singular lowercase
// name (e.g. standups_teammates => standupteammate), or the plural one if
// that's reserved (e.g. types)
func (t *Table) Package() string {
	if name := strings.ToLower(t.Pascal()); !reserved(name, t.root) {
		return name
	}
	return strings.ToLower(t.Plural())
}

// Path of the table's file (e.g. task/task.go)
func (t *Table) Path() string {
	return path.Join(t.Package(), t.Package()+".go")
}

// declared are the names that every table package declares
var declared = []string{"Condition", "Input", "Filter", "Sort", "Includes", "Model", "New", "Where", "OrderBy", "Limit", "Offset", "Include", "Create", "Find"}

// Aliased is true if the table's package aliases its row type, which it
// doesn't when the name is already declared (e.g. inputs => Input)
func (t *Table) Aliased() bool {
	return !slices.Contains(declared, t.Pascal())
}

// Row is the row type in the table's package (e.g. Task or pogo.Input)
func (t *Table) Row() string {
	if t.Aliased() {
		return t.Pascal()
	}
	return t.Qualified()
}

// Qualified is the row type in the root package (e.g. pogo.Task)
func (t *Table) Qualified() string {
	return t.root + "." + t.Pascal()
}

// Targets are the other tables whose rows the table's rows can include
func (t *Table) Targets() (targets []*Table) {
	for _, include := range t.Includes {
		if include.Target != t && !slices.Contains(targets, include.Target) {
			targets = append(targets, include.Target)
		}
	}
	return targets
}

// Var is the variable that describes the table in the package of a table
// that includes its rows (e.g. projectsTable)
func (t *Table) Var() string {
	return t.CamelPlural() + "Table"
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

// SQLName is the quoted name of the table (e.g. "blogs")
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
		columns[i] = t.column(column)
	}
	return columns
}

// Select is the list of columns to read into the row (e.g. "id", "name").
// JSON is stored as text, which only scans into json.RawMessage as a blob.
func (t *Table) Select() string {
	columns := t.Columns()
	selects := make([]string, len(columns))
	for i, column := range columns {
		selects[i] = column.SQLName()
		if column.JSONInput() {
			selects[i] = "CAST(" + selects[i] + " AS BLOB)"
		}
	}
	return strings.Join(selects, ", ")
}

// column of the table
func (t *Table) column(column *pogo.Column) *Column {
	return &Column{t.table, column}
}

// Defaults of the columns in order, as a Go slice of the SQL that a row uses
// for a column it doesn't set (e.g. []string{`NULL`, `(0)`})
func (t *Table) Defaults() string {
	columns := t.Columns()
	defaults := make([]string, len(columns))
	for i, column := range columns {
		defaults[i] = "`" + column.Default() + "`"
	}
	return "[]string{" + strings.Join(defaults, ", ") + "}"
}

// PrimaryKey of the table or nil if there isn't one
func (t *Table) PrimaryKey() *Key {
	if t.table.PrimaryKey == nil {
		return nil
	}
	return &Key{t, t.table.PrimaryKey.Columns}
}

// Keys are the primary key and unique constraints of the table. Constraints
// on the same columns are only included once.
func (t *Table) Keys() (keys []*Key) {
	if pk := t.PrimaryKey(); pk != nil {
		keys = append(keys, pk)
	}
	for _, unique := range t.table.UniqueConstraints {
		keys = append(keys, &Key{t, unique.Columns})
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

// Sorts are the ways to order rows by the column. NULLs sort first with ASC
// and last with DESC, so nullable columns can also flip that.
func (c *Column) Sorts() []*Sort {
	// columns without a Go type may hold values of any type
	if c.Fallback() {
		return nil
	}
	if !c.column.Nullable {
		return []*Sort{{"Asc", "ASC", "ASC"}, {"Desc", "DESC", "DESC"}}
	}
	return []*Sort{
		{"Asc", "ASC", "ASC with NULLs first"},
		{"Desc", "DESC", "DESC with NULLs last"},
		{"AscNullsLast", "ASC NULLS LAST", "ASC with NULLs last"},
		{"DescNullsFirst", "DESC NULLS FIRST", "DESC with NULLs first"},
	}
}

// JSON key of the column. It's not a Go identifier, so it uses text instead
// of gotext, which renames keywords (e.g. type => _type).
func (c *Column) JSON() string {
	return strings.ToLower(text.Snake(c.column.Name))
}

// Default is the SQL for the column's default, which a row that doesn't set
// the column uses when other rows in the same INSERT do. SQLite doesn't have
// DEFAULT in VALUES. Without a default it's NULL, which also gives an INTEGER
// PRIMARY KEY a new rowid.
func (c *Column) Default() string {
	if c.column.Default == nil {
		return "NULL"
	}
	return "(" + *c.column.Default + ")"
}

// JSONInput is true for JSON columns, whose inputs are marshaled to JSON
func (c *Column) JSONInput() bool {
	_, ok := resolve(c.column.Type).(*types.JSON)
	return ok
}

// Value wraps the param expression, so it's written in the column's format
// (e.g. table.Time(value, true) for a date)
func (c *Column) Value(expr string) string {
	switch resolve(c.column.Type).(type) {
	case *types.JSON:
		return "table.JSON(" + expr + ")"
	case *types.Date:
		return "table.Time(" + expr + ", true)"
	case *types.Timestamp:
		return "table.Time(" + expr + ", false)"
	}
	return expr
}

// List copies the values of the param expression into a list param, written
// in the column's format (e.g. table.List(values))
func (c *Column) List(expr string) string {
	switch resolve(c.column.Type).(type) {
	case *types.Date:
		return "table.Times(" + expr + ", true)"
	case *types.Timestamp:
		return "table.Times(" + expr + ", false)"
	}
	return "table.List(" + expr + ")"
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

// In is the format of the column's In filter, which includes find related
// rows with (e.g. "id" IN (%s))
func (c *Column) In() string {
	in := c.Pascal() + "In"
	for _, where := range c.Wheres() {
		if where.Method == in {
			return where.Format
		}
	}
	return ""
}

// InputType is the type that inputs and filters take for the column. JSON
// columns take any value, which is marshaled to JSON.
func (c *Column) InputType() string {
	if c.JSONInput() {
		return "any"
	}
	return c.GoType()
}

// TypeName is the name of the column's database type (e.g. geometry)
func (c *Column) TypeName() string {
	return c.column.Type.String()
}

// Fallback is true if the column's type doesn't map to a Go type, so it's read
// as a string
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
// which database/sql can read any value into.
func toGoType(t types.Type) (*goType, bool) {
	switch resolve(t).(type) {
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
	case *types.String, *types.UUID, *types.Time:
		return &goType{name: "string"}, true
	case *types.Date, *types.Timestamp:
		return &goType{name: "time.Time", importPath: "time"}, true
	case *types.JSON:
		return &goType{name: "json.RawMessage", importPath: "encoding/json"}, true
	case *types.Bytes:
		return &goType{name: "[]byte"}, true
	default:
		return &goType{name: "string"}, false
	}
}

// Key is a set of columns that uniquely identify a row
type Key struct {
	table   *Table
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
		params[i] = param(column) + " " + k.table.column(column).InputType()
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
		positions[i] = strconv.Itoa(slices.Index(k.table.table.Columns, column))
	}
	return "[]int{" + strings.Join(positions, ", ") + "}"
}

// param is the name of a key column's parameter, which can't shadow the other
// identifiers in the key's functions
func param(column *pogo.Column) string {
	name := gotext.Camel(column.Name)
	switch name {
	case "ctx", "db", "input", "conds", "table", "model":
		return name + "Value"
	}
	return name
}

// reserved is true if a table's package can't have the name, because it's a
// keyword, it shadows a predeclared identifier or it's the root package's
func reserved(name, root string) bool {
	return token.IsKeyword(name) || gotypes.Universe.Lookup(name) != nil || name == root
}
