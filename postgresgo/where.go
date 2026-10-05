package postgresgo

import (
	"fmt"
	"strconv"

	"github.com/matthewmueller/pogo/types"
)

// Where is a method on the where builder that filters rows by a column
type Where struct {
	Method      string // e.g. NameContains
	Param       string // e.g. value string
	Arg         string // e.g. value or append([]int{}, values...)
	Format      string // e.g. "name" LIKE '%%' || %s || '%%'
	NullFormat  string // used when a nullable value is nil
	Description string // e.g. "name" contains value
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
	in = []*operator{
		{"In", `%s = ANY(%%s)`, "is in", true},
		{"NotIn", `%s != ALL(%%s)`, "is not in", true},
	}
	like = []*operator{
		{"Contains", `%s LIKE '%%%%' || %%s || '%%%%'`, "contains", false},
		{"NotContains", `%s NOT LIKE '%%%%' || %%s || '%%%%'`, "doesn't contain", false},
		{"StartsWith", `%s LIKE %%s || '%%%%'`, "starts with", false},
		{"NotStartsWith", `%s NOT LIKE %%s || '%%%%'`, "doesn't start with", false},
		{"EndsWith", `%s LIKE '%%%%' || %%s`, "ends with", false},
		{"NotEndsWith", `%s NOT LIKE '%%%%' || %%s`, "doesn't end with", false},
	}
	array = []*operator{
		{"All", `%s @> %%s`, "contains all of", false},
		{"NotAll", `NOT (%s @> %%s)`, "doesn't contain all of", false},
		{"Any", `%s && %%s`, "contains any of", false},
		{"NotAny", `NOT (%s && %%s)`, "doesn't contain any of", false},
	}
)

// operators that apply to the type. Types without equality in Postgres (json
// and xml) don't have any.
func operators(t types.Type) []*operator {
	switch t := t.(type) {
	case *types.String:
		return concat(equal, like, compare, in)
	case *types.Int16, *types.Int32, *types.Int64, *types.Float32, *types.Float64, *types.Decimal,
		*types.Date, *types.Time, *types.Timestamp:
		return concat(equal, compare, in)
	case *types.UUID, *types.Bytes:
		return concat(equal, in)
	case *types.Enum:
		// pgx can't encode arrays of custom types, so send text[] and cast it
		cast := "::text[]::" + strconv.Quote(t.Name) + "[]"
		return concat(equal, []*operator{
			{"In", `%s = ANY(%%s` + cast + `)`, "is in", true},
			{"NotIn", `%s != ALL(%%s` + cast + `)`, "is not in", true},
		})
	case *types.Bool:
		return equal
	case *types.Array:
		return concat(equal, array)
	case *types.JSON:
		if t.Binary {
			return equal
		}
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
func (c *Column) Wheres() ([]*Where, error) {
	t, err := resolve(c.column.Type)
	if err != nil {
		return nil, fmt.Errorf("postgresgo: unable to generate column %s.%s: %w", c.table.Name, c.column.Name, err)
	}
	goType, err := c.GoType()
	if err != nil {
		return nil, err
	}
	name, pascal := c.SQLName(), c.Pascal()
	var wheres []*Where
	for _, op := range operators(t) {
		where := &Where{
			Method:      pascal + op.suffix,
			Param:       "value " + goType,
			Arg:         "value",
			Format:      fmt.Sprintf(op.format, name),
			Description: name + " " + op.description + " value",
		}
		// copy the values so they're never nil (NULL) and can't change after
		if op.variadic {
			where.Param, where.Arg = "values ..."+goType, "append([]"+goType+"{}, values...)"
			where.Description = name + " " + op.description + " values"
		}
		wheres = append(wheres, where)
	}
	// nullable columns can also be compared with NULL
	if c.column.Nullable && len(wheres) > 0 {
		wheres = append(wheres, &Where{
			Method:      "Nullable" + pascal,
			Param:       "value *" + goType,
			Arg:         "value",
			Format:      name + " = %s",
			NullFormat:  name + " IS NULL",
			Description: name + " equals value or is NULL if value is nil",
		}, &Where{
			Method:      "Nullable" + pascal + "Not",
			Param:       "value *" + goType,
			Arg:         "value",
			Format:      name + " != %s",
			NullFormat:  name + " IS NOT NULL",
			Description: name + " doesn't equal value or isn't NULL if value is nil",
		})
	}
	return wheres, nil
}
