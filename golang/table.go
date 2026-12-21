package golang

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

// table is a database table
type table struct {
	table    *pogo.Table
	target   *target    // what the table is generated for
	Includes []*include // what rows can include
}

// Package is the name of the table's package, which is the singular lowercase
// name (e.g. standups_teammates => standupteammate), or the plural one if
// that's reserved (e.g. types)
func (t *table) Package() string {
	if name := strings.ToLower(t.Pascal()); !reserved(name, t.target.root) {
		return name
	}
	return strings.ToLower(t.Plural())
}

// Path of the table's file (e.g. task/task.go)
func (t *table) Path() string {
	return path.Join(t.Package(), t.Package()+".go")
}

// declared are the names that every table package declares
var declared = []string{"Condition", "Input", "Filter", "Sort", "Includes", "New", "Where", "OrderBy", "Limit", "Offset", "Include", "Create", "Find"}

// declaredLocks are the names that table packages declare when rows can be
// locked
var declaredLocks = []string{"Lock", "ForUpdate", "ForNoKeyUpdate", "ForShare", "ForKeyShare"}

// Aliased is true if the table's package aliases its row type, which it
// doesn't when the name is already declared (e.g. inputs => Input)
func (t *table) Aliased() bool {
	return !slices.Contains(declared, t.Pascal()) && !(t.Locks() && slices.Contains(declaredLocks, t.Pascal()))
}

// Row is the row type in the table's package (e.g. Task or pogo.Input)
func (t *table) Row() string {
	if t.Aliased() {
		return t.Pascal()
	}
	return t.Qualified()
}

// Qualified is the row type in the root package (e.g. pogo.Task)
func (t *table) Qualified() string {
	return t.target.root + "." + t.Pascal()
}

// Targets are the other tables whose rows the table's rows can include
func (t *table) Targets() (targets []*table) {
	for _, include := range t.Includes {
		if include.Target != t && !slices.Contains(targets, include.Target) {
			targets = append(targets, include.Target)
		}
	}
	return targets
}

// Var is the variable that describes the table in the package of a table
// that includes its rows (e.g. projectsTable)
func (t *table) Var() string {
	return t.CamelPlural() + "Table"
}

// Pascal is the singular pascal case name used for the row type
// (e.g. standups_teammates => StandupTeammate)
func (t *table) Pascal() string {
	return eachSegment(t.table.Name, gotext.Singular)
}

// Plural is the plural pascal case name used for the table value
// (e.g. standups_teammates => StandupTeammates)
func (t *table) Plural() string {
	return gotext.Plural(t.Pascal())
}

// Camel is the singular camel case name used for row variables
// (e.g. standups_teammates => standupTeammate)
func (t *table) Camel() string {
	return gotext.Camel(t.Pascal())
}

// Backticked is the name of the table in backticks for docs (e.g. `blogs`)
func (t *table) Backticked() string {
	return backtick(t.table.Name)
}

// CamelPlural is the plural camel case name used for row slices
// (e.g. standups_teammates => standupTeammates)
func (t *table) CamelPlural() string {
	return gotext.Camel(t.Plural())
}

// SQLName is the quoted name of the table, qualified with its schema so the
// search_path at runtime can't pick another table (e.g. "public"."blogs")
func (t *table) SQLName() string {
	return qualify(t.table.Schema, t.table.Name)
}

// Comment on the table in the database, split into lines
func (t *table) Comment() []string {
	return lines(t.table.Comment)
}

// Columns of the table in ordinal order
func (t *table) Columns() []*column {
	columns := make([]*column, len(t.table.Columns))
	for i, column := range t.table.Columns {
		columns[i] = t.column(column)
	}
	return columns
}

// Select is the list of columns to read into the row (e.g. "id", "name").
// pgx reads columns without a Go type as text. database/sql reads JSON, which
// SQLite stores as text, as a blob, since it only scans into json.RawMessage
// as one.
func (t *table) Select() string {
	columns := t.Columns()
	selects := make([]string, len(columns))
	for i, column := range columns {
		selects[i] = column.SQLName()
		switch {
		case t.target.driver.databaseSQL:
			if column.JSONInput() {
				selects[i] = "CAST(" + selects[i] + " AS BLOB)"
			}
		case column.Fallback():
			selects[i] += "::text"
		case column.Cast() != "":
			// pgx can read text[] into an enum slice, but not the enum array
			selects[i] += "::text[]"
		}
	}
	return strings.Join(selects, ", ")
}

// Touch is the first column that an update without columns can set to itself,
// so it still locks the rows. Identity columns that are always generated and
// computed columns can't be set, so it's "" when every column is one.
func (t *table) Touch() string {
	for _, column := range t.table.Columns {
		if column.Identity != 'a' && column.Generated == 0 {
			return t.column(column).SQLName()
		}
	}
	return ""
}

// column of the table
func (t *table) column(c *pogo.Column) *column {
	return &column{t.table, c, t.target}
}

// Casts of the columns' params by their position, as a Go map, or "" when no
// column needs one (e.g. map[int]string{2: `::text[]::"status"[]`})
func (t *table) Casts() string {
	var casts []string
	for i, column := range t.Columns() {
		if cast := column.Cast(); cast != "" {
			casts = append(casts, strconv.Itoa(i)+": `"+cast+"`")
		}
	}
	if len(casts) == 0 {
		return ""
	}
	return "map[int]string{" + strings.Join(casts, ", ") + "}"
}

// Defaults of the columns in order, as a Go slice of the SQL that a row uses
// for a column it doesn't set (e.g. []string{`NULL`, `(0)`}), or "" when the
// dialect has DEFAULT in VALUES
func (t *table) Defaults() string {
	if t.target.dialect.Defaults {
		return ""
	}
	columns := t.Columns()
	defaults := make([]string, len(columns))
	for i, column := range columns {
		defaults[i] = "`" + column.Default() + "`"
	}
	return "[]string{" + strings.Join(defaults, ", ") + "}"
}

// Batched is true if the driver sends many statements in one round trip
func (t *table) Batched() bool {
	return !t.target.driver.databaseSQL
}

// Locks is true if rows can be locked with FOR UPDATE and the other locking
// clauses
func (t *table) Locks() bool {
	return t.target.dialect.Locks
}

// ScanFields is true if rows are scanned through their fields() method, which
// database/sql needs
func (t *table) ScanFields() bool {
	return t.target.driver.databaseSQL
}

// PrimaryKey of the table or nil if there isn't one
func (t *table) PrimaryKey() *key {
	if t.table.PrimaryKey == nil {
		return nil
	}
	return &key{t, t.table.PrimaryKey.Columns}
}

// Keys are the primary key and unique constraints of the table. Constraints
// on the same columns are only included once.
func (t *table) Keys() (keys []*key) {
	if pk := t.PrimaryKey(); pk != nil {
		keys = append(keys, pk)
	}
	for _, unique := range t.table.UniqueConstraints {
		keys = append(keys, &key{t, unique.Columns})
	}
	seen := map[string]bool{}
	return slices.DeleteFunc(keys, func(key *key) bool {
		method := key.Method()
		if seen[method] {
			return true
		}
		seen[method] = true
		return false
	})
}

// UpsertKeys are the keys that rows can be upserted by. Database-generated
// keys (e.g. serial ids) are left out, because upserting by a made up id
// doesn't advance the sequence. SQLite's rowids aren't generated, so they're
// kept.
func (t *table) UpsertKeys() []*key {
	return slices.DeleteFunc(t.Keys(), (*key).Generated)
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

// column is a table column
type column struct {
	table  *pogo.Table
	column *pogo.Column
	target *target // what the column is generated for
}

// Name of the column in the database
func (c *column) Name() string {
	return c.column.Name
}

// Comment on the column in the database, split into lines
func (c *column) Comment() []string {
	return lines(c.column.Comment)
}

// Pascal case name of the column
func (c *column) Pascal() string {
	return gotext.Pascal(c.column.Name)
}

// Qualified is the column's name with its table's (e.g. teammates.team_id)
func (c *column) Qualified() string {
	return c.table.Name + "." + c.column.Name
}

// Backticked is the name of the column in backticks for docs (e.g. `team_id`)
func (c *column) Backticked() string {
	return backtick(c.column.Name)
}

// SQLName is the quoted name of the column (e.g. "team_id")
func (c *column) SQLName() string {
	return quote(c.column.Name)
}

// quote an SQL identifier, doubling its quotes (e.g. "say ""hi""")
func quote(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// qualify quotes the name with its schema, if it has one (SQLite's don't)
func qualify(schema, name string) string {
	if schema == "" {
		return quote(name)
	}
	return quote(schema) + "." + quote(name)
}

// Nullable is true if the column can be NULL
func (c *column) Nullable() bool {
	return c.column.Nullable
}

// Ref is a pointer to the column's value in the row variable, which is nil
// when the value is NULL (e.g. &team.ID or team.Email)
func (c *column) Ref(row string) string {
	if c.column.Nullable {
		return row + "." + c.Pascal()
	}
	return "&" + row + "." + c.Pascal()
}

// sort is an ORDER BY direction for a column
type sort struct {
	Method      string // e.g. DescNullsLast
	SQL         string // e.g. DESC NULLS LAST
	Description string // e.g. DESC with NULLs last
}

// Sorts are the ways to order rows by the column. NULLs sort last with ASC and
// first with DESC, unless the dialect sorts them first, so nullable columns
// can also flip that.
func (c *column) Sorts() []*sort {
	// the database may not be able to order types without a Go type
	if c.Fallback() {
		return nil
	}
	if !c.column.Nullable {
		return []*sort{{"Asc", "ASC", "ASC"}, {"Desc", "DESC", "DESC"}}
	}
	if c.target.dialect.NullsFirst {
		return []*sort{
			{"Asc", "ASC", "ASC with NULLs first"},
			{"Desc", "DESC", "DESC with NULLs last"},
			{"AscNullsLast", "ASC NULLS LAST", "ASC with NULLs last"},
			{"DescNullsFirst", "DESC NULLS FIRST", "DESC with NULLs first"},
		}
	}
	return []*sort{
		{"Asc", "ASC", "ASC with NULLs last"},
		{"Desc", "DESC", "DESC with NULLs first"},
		{"AscNullsFirst", "ASC NULLS FIRST", "ASC with NULLs first"},
		{"DescNullsLast", "DESC NULLS LAST", "DESC with NULLs last"},
	}
}

// JSON key of the column. It's not a Go identifier, so it uses text instead
// of gotext, which renames keywords (e.g. type => _type).
func (c *column) JSON() string {
	return strings.ToLower(text.Snake(c.column.Name))
}

// Cast is what the column's params need to be cast to, because pgx can't
// encode them as is. Enum arrays are sent as text[] and cast to the enum array.
func (c *column) Cast() string {
	if array, ok := resolve(c.column.Type).(*types.Array); ok {
		if enum, ok := resolve(array.Inner).(*types.Enum); ok {
			return enumArrayCast(enum)
		}
	}
	return ""
}

// Default is the SQL for the column's default, which a row that doesn't set
// the column uses when other rows in the same INSERT do, in dialects without
// DEFAULT in VALUES. Without a default it's NULL, which also gives an INTEGER
// PRIMARY KEY a new rowid in SQLite.
func (c *column) Default() string {
	if c.column.Default == nil {
		return "NULL"
	}
	return "(" + *c.column.Default + ")"
}

// JSONInput is true for JSON columns, whose inputs are marshaled to JSON
func (c *column) JSONInput() bool {
	_, ok := resolve(c.column.Type).(*types.JSON)
	return ok
}

// Value wraps the param expression, so database/sql writes it in the
// database's format (e.g. table.Time(value, true) for a date)
func (c *column) Value(expr string) string {
	if !c.target.driver.databaseSQL {
		return expr
	}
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

// List copies the values of the param expression, so they can't change after
// (e.g. append([]int{}, values...)). Without arrays in the dialect, they're a
// list param written in the database's format (e.g. table.List(values)).
func (c *column) List(expr string) string {
	if c.target.dialect.Arrays {
		return "append([]" + c.InputType() + "{}, " + expr + "...)"
	}
	if c.target.driver.databaseSQL {
		switch resolve(c.column.Type).(type) {
		case *types.Date:
			return "table.Times(" + expr + ", true)"
		case *types.Timestamp:
			return "table.Times(" + expr + ", false)"
		}
	}
	return "table.List(" + expr + ")"
}

// enumArrayCast casts a text[] param to an array of the enum. pgx can't encode
// arrays of custom types.
func enumArrayCast(enum *types.Enum) string {
	return "::text[]::" + qualify(enum.Schema, enum.Name) + "[]"
}

// Type is the Go type of the row's field in the root package, which is a
// pointer if nullable
func (c *column) Type() string {
	goType, _ := toGoType(c.column.Type, "")
	if c.column.Nullable {
		return "*" + goType.name
	}
	return goType.name
}

// GoType is the Go type of the column's values in the table packages,
// ignoring nullability
func (c *column) GoType() string {
	return c.goType().name
}

// In is the format of the column's In filter, which includes find related
// rows with (e.g. "id" = ANY(%s))
func (c *column) In() string {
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
func (c *column) InputType() string {
	if c.JSONInput() {
		return "any"
	}
	return c.GoType()
}

// TypeName is the name of the column's database type (e.g. public.point)
func (c *column) TypeName() string {
	// composite types print as their definition
	if t, ok := resolve(c.column.Type).(*types.Struct); ok {
		return t.Identifier()
	}
	return c.column.Type.String()
}

// Fallback is true if the column's type doesn't map to a Go type, so it's read
// and written as text
func (c *column) Fallback() bool {
	_, ok := toGoType(c.column.Type, "")
	return !ok
}

// goType is a Go type along with the import path it needs
type goType struct {
	name       string
	importPath string
}

func (c *column) goType() *goType {
	goType, _ := toGoType(c.column.Type, c.target.root+".")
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

// toGoType maps the type to a Go type, whose enums are qualified by the
// qualifier (e.g. pogo.). Types without one fall back to string, which pgx can
// write as text, and they're read as text too (see Table.Select).
func toGoType(t types.Type, qualifier string) (*goType, bool) {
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
		inner, ok := toGoType(t.Inner, qualifier)
		if !ok {
			return &goType{name: "string"}, false
		}
		return &goType{name: "[]" + inner.name, importPath: inner.importPath}, true
	case *types.Enum:
		return &goType{name: qualifier + gotext.Pascal(t.Name)}, true
	default:
		return &goType{name: "string"}, false
	}
}

// key is a set of columns that uniquely identify a row
type key struct {
	table   *table
	columns []*pogo.Column
}

// Method is the suffix of the key's methods (e.g. FindByTeamIDAndName)
func (k *key) Method() string {
	names := make([]string, len(k.columns))
	for i, column := range k.columns {
		names[i] = gotext.Pascal(column.Name)
	}
	return strings.Join(names, "And")
}

// Params of the key's methods (e.g. teamID int, name string)
func (k *key) Params() string {
	params := make([]string, len(k.columns))
	for i, column := range k.columns {
		params[i] = param(column) + " " + k.table.column(column).InputType()
	}
	return strings.Join(params, ", ")
}

// Args are the names of the key's params (e.g. teamID, name)
func (k *key) Args() string {
	args := make([]string, len(k.columns))
	for i, column := range k.columns {
		args[i] = param(column)
	}
	return strings.Join(args, ", ")
}

// Where filters by the key's params (e.g. .TeamID(teamID).Name(name))
func (k *key) Where() string {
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
func (k *key) Backticked() string {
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
func (k *key) Positions() string {
	positions := make([]string, len(k.columns))
	for i, column := range k.columns {
		positions[i] = strconv.Itoa(slices.Index(k.table.table.Columns, column))
	}
	return "[]int{" + strings.Join(positions, ", ") + "}"
}

// Columns are the quoted SQL names of the key's columns as a Go slice
// (e.g. []string{`"id"`} or []string{`"org_id"`, `"slug"`})
func (k *key) Columns() string {
	cols := make([]string, len(k.columns))
	for i, column := range k.columns {
		cols[i] = "`" + quote(column.Name) + "`"
	}
	return "[]string{" + strings.Join(cols, ", ") + "}"
}

// Generated is true if the database generates every column in the key, like
// serial and identity columns
func (k *key) Generated() bool {
	for _, column := range k.columns {
		serial := column.Default != nil && strings.HasPrefix(*column.Default, "nextval(")
		if !serial && column.Identity == 0 && column.Generated == 0 {
			return false
		}
	}
	return true
}

// param is the name of a key column's parameter, which can't shadow the other
// identifiers in the key's functions
func param(column *pogo.Column) string {
	name := gotext.Camel(column.Name)
	switch name {
	case "ctx", "db", "input", "conds", "table":
		return name + "Value"
	}
	return name
}

// reserved is true if a table's package can't have the name, because it's a
// keyword, it shadows a predeclared identifier or it's the root package's
func reserved(name, root string) bool {
	return token.IsKeyword(name) || gotypes.Universe.Lookup(name) != nil || name == root
}

// enum is a database enum type
type enum struct {
	enum *types.Enum
}

// Name of the enum in the database
func (e *enum) Name() string {
	return e.enum.Name
}

// Pascal case name of the enum
func (e *enum) Pascal() string {
	return gotext.Pascal(e.enum.Name)
}

// Values of the enum
func (e *enum) Values() []*enumValue {
	values := make([]*enumValue, len(e.enum.Values))
	for i, value := range e.enum.Values {
		values[i] = &enumValue{value}
	}
	return values
}

// enumValue is a value of an enum
type enumValue struct {
	Label string
}

// Pascal case name of the value
func (v *enumValue) Pascal() string {
	return gotext.Pascal(v.Label)
}
