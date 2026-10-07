package sqlitego

import (
	"fmt"

	"github.com/matthewmueller/pogo/types"
)

// Where is a method on the where builder that filters rows by a column
type Where struct {
	Method      string // e.g. NameContains
	Param       string // e.g. value string
	Arg         string // e.g. value, table.List(values) or table.Times(values, false)
	Format      string // e.g. "name" LIKE '%%' || %s || '%%'
	NullFormat  string // used when a nullable value is nil
	Description string // e.g. `name` contains value
}

// operator filters a column, where format has a %s for the column
type operator struct {
	suffix      string
	format      string
	description string
	variadic    bool
}

var (
	equal = []*operator{
		{"", `%s = %%s`, "equals", false},
		{"Not", `%s != %%s`, "doesn't equal", false},
	}
	compare = []*operator{
		{"Lt", `%s < %%s`, "is less than", false},
		{"Lte", `%s <= %%s`, "is less than or equal to", false},
		{"Gt", `%s > %%s`, "is greater than", false},
		{"Gte", `%s >= %%s`, "is greater than or equal to", false},
	}
	// the values are a list param, which expands to a param for each value
	in = []*operator{
		{"In", `%s IN (%%s)`, "is in", true},
		{"NotIn", `%s NOT IN (%%s)`, "is not in", true},
	}
	// LIKE ignores the case of ASCII letters in SQLite
	like = []*operator{
		{"Contains", `%s LIKE '%%%%' || %%s || '%%%%'`, "contains", false},
		{"NotContains", `%s NOT LIKE '%%%%' || %%s || '%%%%'`, "doesn't contain", false},
		{"StartsWith", `%s LIKE %%s || '%%%%'`, "starts with", false},
		{"NotStartsWith", `%s NOT LIKE %%s || '%%%%'`, "doesn't start with", false},
		{"EndsWith", `%s LIKE '%%%%' || %%s`, "ends with", false},
		{"NotEndsWith", `%s NOT LIKE '%%%%' || %%s`, "doesn't end with", false},
	}
)

// operators that apply to the type. JSON is compared as text, which isn't
// meaningful, so it doesn't have any.
func operators(t types.Type) []*operator {
	switch t.(type) {
	case *types.String:
		return concat(equal, like, compare, in)
	case *types.Int16, *types.Int32, *types.Int64, *types.Float32, *types.Float64, *types.Decimal,
		*types.Date, *types.Time, *types.Timestamp:
		return concat(equal, compare, in)
	case *types.UUID, *types.Bytes:
		return concat(equal, in)
	case *types.Bool:
		return equal
	}
	return nil
}

func concat(operators ...[]*operator) (all []*operator) {
	for _, ops := range operators {
		all = append(all, ops...)
	}
	return all
}

// Wheres are the methods for filtering rows by the column
func (c *Column) Wheres() []*Where {
	inputType, goType := c.InputType(), c.GoType()
	name, backticked, pascal := c.SQLName(), c.Backticked(), c.Pascal()
	var wheres []*Where
	for _, op := range operators(resolve(c.column.Type)) {
		where := &Where{
			Method:      pascal + op.suffix,
			Param:       "value " + inputType,
			Arg:         c.Value("value"),
			Format:      fmt.Sprintf(op.format, name),
			Description: backticked + " " + op.description + " value",
		}
		// copy the values, so they can't change after
		if op.variadic {
			where.Param, where.Arg = "values ..."+inputType, c.List("values")

			where.Description = backticked + " " + op.description + " values"
		}
		wheres = append(wheres, where)
	}
	// nullable columns can also be compared with NULL
	if c.column.Nullable && len(wheres) > 0 {
		wheres = append(wheres, &Where{
			Method:      "Nullable" + pascal,
			Param:       "value *" + goType,
			Arg:         c.Value("value"),
			Format:      name + " = %s",
			NullFormat:  name + " IS NULL",
			Description: backticked + " equals value or is NULL if value is nil",
		}, &Where{
			Method:      "Nullable" + pascal + "Not",
			Param:       "value *" + goType,
			Arg:         c.Value("value"),
			Format:      name + " != %s",
			NullFormat:  name + " IS NOT NULL",
			Description: backticked + " doesn't equal value or isn't NULL if value is nil",
		})
	}
	return wheres
}
