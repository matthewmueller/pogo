package lint

import (
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// call checks a call to a function of a table's package for mistakes that
// pogo reports at runtime or that do something other than intended
func (c *checker) call(call *ssa.Call) {
	fn, row := tableFunc(call)
	if fn == nil {
		return
	}
	// ctx and db are the first arguments
	name, args := fn.Name(), call.Call.Args
	switch {
	case name == "UpdateMany":
		c.filter(call, row, name, args[3], "UpdateAll", "update")
		c.columns(call, name, args[2])
		c.writeOrder(name, row, args[4], "update")
	case name == "ExecUpdateMany":
		c.filter(call, row, name, args[3], "ExecUpdateAll", "update")
		c.columns(call, name, args[2])
		c.writeOrder(name, row, args[4], "update")
	case name == "DeleteMany":
		c.filter(call, row, name, args[2], "DeleteAll", "delete")
		c.writeOrder(name, row, args[3], "delete")
	case name == "ExecDeleteMany":
		c.filter(call, row, name, args[2], "ExecDeleteAll", "delete")
		c.writeOrder(name, row, args[3], "delete")
	case name == "UpdateAll" || name == "ExecUpdateAll" || strings.HasPrefix(name, "UpdateBy"):
		c.columns(call, name, args[len(args)-1])
	case isFind(name):
		c.order(args[len(args)-1], false)
	default:
		c.upsert(call, fn, args)
	}
}

// filter reports an update or delete whose filter doesn't have a condition,
// which returns an error instead of changing every row
func (c *checker) filter(call *ssa.Call, row *types.Named, name string, where ssa.Value, all, verb string) {
	if !isNil(where) {
		if calls, ok := built(where); !ok || len(calls) > 1 {
			return
		}
	}
	c.report(call.Pos(), "pogo: %s needs a filter with a condition, or use %s.%s to %s every row", name, c.table(row), all, verb)
}

// columns reports an update whose input doesn't set a column, which sets no
// values
func (c *checker) columns(call *ssa.Call, name string, input ssa.Value) {
	if !isNil(input) {
		if calls, ok := built(input); !ok || len(calls) > 1 {
			return
		}
	}
	c.report(call.Pos(), "pogo: %s doesn't change anything, because the input doesn't set a column", name)
}

// upserts are the functions that need their input to set the columns of the
// key that they're named for (e.g. UpsertByOrgIDAndSlug), which return an
// error otherwise. The input to check is the first one after ctx and db.
var upserts = []string{"UpsertManyBy", "UpsertWithBy", "UpsertBy", "FindOrCreateBy"}

// upsert reports an upsert whose input doesn't set its key's columns
func (c *checker) upsert(call *ssa.Call, fn *types.Func, args []ssa.Value) {
	for _, prefix := range upserts {
		key, ok := strings.CutPrefix(fn.Name(), prefix)
		if !ok {
			continue
		}
		inputs := []ssa.Value{args[2]}
		if prefix == "UpsertManyBy" {
			if inputs, ok = elements(args[2]); !ok {
				return
			}
		}
		for _, input := range inputs {
			// each input of UpsertMany is reported where it's built
			pos := call.Pos()
			if prefix == "UpsertManyBy" {
				pos = input.Pos()
			}
			c.key(pos, fn.Name(), key, input)
		}
		return
	}
}

// key reports an input that doesn't set the key's columns
func (c *checker) key(pos token.Pos, name, key string, input ssa.Value) {
	calls, ok := built(input)
	if !ok {
		return
	}
	columns := split(rowOf(input.Type()), key)
	set := map[string]bool{}
	for _, call := range calls[1:] {
		set[strings.TrimPrefix(methodOf(call).Name(), "Nullable")] = true
	}
	var missing []string
	for _, column := range columns {
		if !set[column] {
			missing = append(missing, column)
		}
	}
	if len(missing) == 0 {
		return
	}
	c.report(pos, "pogo: %s needs the input to set %s", name, and(missing))
}

// split the name of a key into the input's methods that set its columns (e.g.
// OrgIDAndSlug => OrgID, Slug). Columns can have And in their name, so each
// way to split it is tried.
func split(input *types.Named, key string) []string {
	if hasMethod(input, key) {
		return []string{key}
	}
	for i := strings.Index(key, "And"); i >= 0; i = next(key, i) {
		if !hasMethod(input, key[:i]) {
			continue
		}
		if rest := split(input, key[i+len("And"):]); rest != nil {
			return append([]string{key[:i]}, rest...)
		}
	}
	return nil
}

// next index of And in the key after i, or -1 if there isn't one
func next(key string, i int) int {
	j := strings.Index(key[i+1:], "And")
	if j < 0 {
		return -1
	}
	return i + 1 + j
}

// hasMethod is true if the type has the method
func hasMethod(t *types.Named, name string) bool {
	method, _, _ := types.LookupFieldOrMethod(types.NewPointer(t), true, t.Obj().Pkg(), name)
	_, ok := method.(*types.Func)
	return ok
}

// order reports an Offset without an Order, which skips rows in an arbitrary
// order, and a Limit without an Order in an include, which picks arbitrary
// rows for each row. Includes are checked with the conditions they're given.
func (c *checker) order(v ssa.Value, included bool) {
	values, ok := elements(v)
	if !ok {
		return
	}
	sorted := false
	var limits []*ssa.Call
	for _, value := range values {
		switch value := value.(type) {
		case *ssa.MakeInterface:
			calls, ok := built(value.X)
			switch {
			case !ok:
				// a condition that isn't known may sort the rows
				sorted = true
			case funcOf(calls[0]).Name() == "OrderBy":
				sorted = true
			case funcOf(calls[0]).Name() == "Include":
				for _, call := range calls[1:] {
					c.order(call.Call.Args[len(call.Call.Args)-1], true)
				}
			}
		case *ssa.Call:
			if fn, _ := tableFunc(value); fn != nil && (fn.Name() == "Offset" || included && fn.Name() == "Limit") {
				limits = append(limits, value)
			}
		}
	}
	if sorted {
		return
	}
	for _, limit := range limits {
		fn, row := tableFunc(limit)
		if !included {
			c.report(limit.Pos(), "pogo: Offset without OrderBy skips arbitrary rows: sort them with %s.OrderBy()", c.table(row))
			continue
		}
		verb := "picks"
		if fn.Name() == "Offset" {
			verb = "skips"
		}
		c.report(limit.Pos(), "pogo: %s without OrderBy in an include %s arbitrary rows for each row: sort them with %s.OrderBy()", fn.Name(), verb, c.table(row))
	}
}

// writeOrder reports conditions that aren't allowed on updates and deletes
// (Include, Offset), a Limit without OrderBy, and an OrderBy without Limit or
// lock
func (c *checker) writeOrder(name string, row *types.Named, v ssa.Value, verb string) {
	values, ok := elements(v)
	if !ok || len(values) == 0 {
		return
	}
	var orders, limits []*ssa.Call
	locked, unknown := false, false
	for _, value := range values {
		switch value := value.(type) {
		case *ssa.MakeInterface:
			calls, ok := built(value.X)
			if !ok {
				unknown = true
				continue
			}
			switch funcOf(calls[0]).Name() {
			case "OrderBy":
				orders = append(orders, calls[0])
			case "Include":
				c.report(calls[0].Pos(), "pogo: Include can't be used with %s", name)
			case "ForUpdate", "ForNoKeyUpdate", "ForShare", "ForKeyShare":
				locked = true
			}
		case *ssa.Call:
			fn, _ := tableFunc(value)
			switch {
			case fn == nil:
				unknown = true
			case fn.Name() == "Limit":
				limits = append(limits, value)
			case fn.Name() == "Offset":
				c.report(value.Pos(), "pogo: Offset can't be used with %s", name)
			}
		default:
			unknown = true
		}
	}
	if unknown {
		return
	}
	if len(limits) > 0 && len(orders) == 0 {
		for _, limit := range limits {
			c.report(limit.Pos(), "pogo: Limit without OrderBy %ss arbitrary rows: sort them with %s.OrderBy()", verb, c.table(row))
		}
	}
	if len(orders) > 0 && len(limits) == 0 && !locked {
		for _, order := range orders {
			c.report(order.Pos(), "pogo: OrderBy without Limit has no effect on %s: add %s.Limit()", name, c.table(row))
		}
	}
}

// isNil is true if the value is nil
// isFind is true for the methods that find rows by conditions
func isFind(name string) bool {
	return name == "Find" || name == "FindMany" || strings.HasPrefix(name, "FindBy")
}

func isNil(v ssa.Value) bool {
	k, ok := v.(*ssa.Const)
	return ok && k.IsNil()
}

// and joins the names like a sentence (e.g. OrgID and Slug)
func and(names []string) string {
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// report a diagnostic unless a //pogo:ignore comment ignores its line
func (c *checker) report(pos token.Pos, format string, args ...any) {
	if position := c.pass.Fset.Position(pos); c.ignored[line{position.Filename, position.Line}] {
		return
	}
	c.pass.Reportf(pos, format, args...)
}
