package golang

import (
	"fmt"
	"slices"
	"strings"

	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/types"
)

// where is a method on the where builder that filters rows by a column
type where struct {
	Method      string // e.g. NameContains
	Param       string // e.g. value string
	Arg         string // e.g. value or append([]int{}, values...)
	Format      string // e.g. "name" LIKE %s ESCAPE '\'
	NullFormat  string // used when a nullable value is nil
	Description string // e.g. `name` contains value
}

// operator filters a column, where format has a %s for the column
type operator struct {
	suffix      string
	format      string
	description string
	variadic    bool
	pattern     string // the LIKE pattern that the value is escaped into, e.g. %value%
}

var (
	equal = []*operator{
		{"", `%s = %%s`, "equals", false, ""},
		{"Not", `%s != %%s`, "doesn't equal", false, ""},
	}
	compare = []*operator{
		{"Lt", `%s < %%s`, "is less than", false, ""},
		{"Lte", `%s <= %%s`, "is less than or equal to", false, ""},
		{"Gt", `%s > %%s`, "is greater than", false, ""},
		{"Gte", `%s >= %%s`, "is greater than or equal to", false, ""},
	}
	// LIKE patterns are made in Go, not concatenated in SQL, so the value's
	// wildcards can be escaped and SQLite can search a NOCASE index with a
	// prefix pattern.
	// \ is Postgres's default escape character, but SQLite doesn't have one.
	like = []*operator{
		{"Contains", `%s LIKE %%s ESCAPE '\'`, "contains", false, "%value%"},
		{"NotContains", `%s NOT LIKE %%s ESCAPE '\'`, "doesn't contain", false, "%value%"},
		{"StartsWith", `%s LIKE %%s ESCAPE '\'`, "starts with", false, "value%"},
		{"NotStartsWith", `%s NOT LIKE %%s ESCAPE '\'`, "doesn't start with", false, "value%"},
		{"EndsWith", `%s LIKE %%s ESCAPE '\'`, "ends with", false, "%value"},
		{"NotEndsWith", `%s NOT LIKE %%s ESCAPE '\'`, "doesn't end with", false, "%value"},
	}
	array = []*operator{
		{"All", `%s @> %%s`, "contains all of", false, ""},
		{"NotAll", `NOT (%s @> %%s)`, "doesn't contain all of", false, ""},
		{"Any", `%s && %%s`, "contains any of", false, ""},
		{"NotAny", `NOT (%s && %%s)`, "doesn't contain any of", false, ""},
	}
)

// in finds rows whose column is one of the values, which are an array param
// or, without arrays in the dialect, a list that expands to a param for each
func in(dialect *pogo.Dialect) []*operator {
	if dialect.Arrays {
		return []*operator{
			{"In", `%s = ANY(%%s)`, "is in", true, ""},
			{"NotIn", `%s != ALL(%%s)`, "is not in", true, ""},
		}
	}
	return []*operator{
		{"In", `%s IN (%%s)`, "is in", true, ""},
		{"NotIn", `%s NOT IN (%%s)`, "is not in", true, ""},
	}
}

// operators that apply to the type in the dialect. Types without equality
// (json, unless it's binary and the dialect compares it, and xml) don't have
// any.
func operators(dialect *pogo.Dialect, t types.Type) []*operator {
	in := in(dialect)
	switch t := t.(type) {
	case *types.String:
		return slices.Concat(equal, like, compare, in)
	case *types.Int16, *types.Int32, *types.Int64, *types.Float32, *types.Float64, *types.Decimal,
		*types.Date, *types.Time, *types.Timestamp:
		return slices.Concat(equal, compare, in)
	case *types.UUID, *types.Bytes:
		return slices.Concat(equal, in)
	case *types.Enum:
		return slices.Concat(equal, withCast(in, enumArrayCast(t)))
	case *types.Bool:
		return equal
	case *types.Array:
		if enum, ok := resolve(t.Inner).(*types.Enum); ok {
			return withCast(slices.Concat(equal, array), enumArrayCast(enum))
		}
		return slices.Concat(equal, array)
	case *types.JSON:
		if t.Binary {
			return equal
		}
	}
	return nil
}

// withCast casts the operators' params, e.g. so a text[] param can be
// compared with an enum array
func withCast(operators []*operator, cast string) []*operator {
	cast = strings.ReplaceAll(cast, "%", "%%")
	casted := make([]*operator, len(operators))
	for i, op := range operators {
		op := *op
		op.format = strings.ReplaceAll(op.format, "%%s", "%%s"+cast)
		casted[i] = &op
	}
	return casted
}

// Wheres are the methods for filtering rows by the column
func (c *column) Wheres() []*where {
	inputType, goType := c.InputType(), c.GoType()
	name, backticked, pascal := c.SQLName(), c.Backticked(), c.Pascal()
	var wheres []*where
	for _, op := range operators(c.target.dialect, resolve(c.column.Type)) {
		where := &where{
			Method:      pascal + op.suffix,
			Param:       "value " + inputType,
			Arg:         c.Value("value"),
			Format:      fmt.Sprintf(op.format, name),
			Description: backticked + " " + op.description + " value",
		}
		if prefix, suffix, ok := strings.Cut(op.pattern, "value"); ok {
			where.Arg = fmt.Sprintf("table.Like(%q, %s, %q)", prefix, where.Arg, suffix)
		}
		// copy the values so they're never nil (NULL) and can't change after
		if op.variadic {
			where.Param, where.Arg = "values ..."+inputType, c.List("values")
			where.Description = backticked + " " + op.description + " values"
		}
		wheres = append(wheres, where)
	}
	// nullable columns can also be compared with NULL
	if c.column.Nullable && len(wheres) > 0 {
		wheres = append(wheres, &where{
			Method:      "Nullable" + pascal,
			Param:       "value *" + goType,
			Arg:         c.Value("value"),
			Format:      name + " = %s" + c.Cast(),
			NullFormat:  name + " IS NULL",
			Description: backticked + " equals value or is NULL if value is nil",
		}, &where{
			Method:      "Nullable" + pascal + "Not",
			Param:       "value *" + goType,
			Arg:         c.Value("value"),
			Format:      name + " != %s" + c.Cast(),
			NullFormat:  name + " IS NOT NULL",
			Description: backticked + " doesn't equal value or isn't NULL if value is nil",
		})
	}
	return wheres
}
