package lint

import (
	"go/token"
	"go/types"
	"maps"
	"reflect"
	"slices"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// returns is a fact that a function returns rows that include the same
// associations wherever it returns, so callers know what they include
type returns struct {
	Result   int // position of the rows in the results
	Includes []*include
}

func (*returns) AFact() {}

func (r *returns) String() string {
	return "returns rows that include " + format(r.Includes)
}

// include is an association in a fact, with what its rows include. Facts are
// encoded with gob, so unknown is a field rather than a nil pointer.
type include struct {
	Name     string
	Unknown  bool
	Includes []*include
}

// encode the includes for a fact, sorted by name
func encode(set *includes) []*include {
	var encoded []*include
	for _, name := range slices.Sorted(maps.Keys(*set)) {
		nested := (*set)[name]
		if nested == nil {
			encoded = append(encoded, &include{Name: name, Unknown: true})
			continue
		}
		encoded = append(encoded, &include{Name: name, Includes: encode(nested)})
	}
	return encoded
}

// decode the includes of a fact
func decode(encoded []*include) *includes {
	set := includes{}
	for _, include := range encoded {
		if include.Unknown {
			set[include.Name] = nil
			continue
		}
		set[include.Name] = decode(include.Includes)
	}
	return &set
}

// format the includes like their include methods (e.g. Projects(Lanes), Members)
func format(encoded []*include) string {
	if len(encoded) == 0 {
		return "nothing"
	}
	names := make([]string, len(encoded))
	for i, include := range encoded {
		names[i] = include.Name
		if len(include.Includes) > 0 {
			names[i] += "(" + format(include.Includes) + ")"
		}
	}
	return strings.Join(names, ", ")
}

// includes are the associations that rows included, each with what its own
// rows included. A nil *includes is unknown, and so is a nil association.
type includes map[string]*includes

// union of what both included, which is unknown if either is
func (a *includes) union(b *includes) *includes {
	if a == nil || b == nil {
		return nil
	}
	set := maps.Clone(*a)
	for name, nested := range *b {
		if prev, ok := set[name]; ok {
			nested = prev.union(nested)
		}
		set[name] = nested
	}
	return &set
}

// intersect is what both included, which is unknown if either is
func (a *includes) intersect(b *includes) *includes {
	if a == nil || b == nil {
		return nil
	}
	set := includes{}
	for name, nested := range *a {
		if other, ok := (*b)[name]; ok {
			set[name] = nested.intersect(other)
		}
	}
	return &set
}

// check reports a read of an association that the rows didn't include
func (c *checker) check(addr *ssa.FieldAddr) {
	row, field := association(addr)
	if field == nil || !read(addr) {
		return
	}
	set := c.includes(addr.X)
	if set == nil {
		return
	}
	if _, ok := (*set)[field.Name()]; ok {
		return
	}
	c.report(addr.Pos(), "pogo: %s.%s wasn't included, so it's nil: include it with %s.Include().%s()",
		row.Obj().Name(), field.Name(), c.table(row), field.Name())
}

// includes returns what the rows included, or nil if it's unknown
func (c *checker) includes(v ssa.Value) *includes {
	if set, ok := c.sets[v]; ok {
		return set
	}
	// unknown until traced, which ends cycles through loops
	c.sets[v] = nil
	set := c.trace(v)
	c.sets[v] = set
	return set
}

// trace the rows back to the query that found them
func (c *checker) trace(v ssa.Value) *includes {
	switch v := v.(type) {
	case *ssa.Call:
		return masked(v, c.result(v, 0))
	case *ssa.Extract:
		if call, ok := v.Tuple.(*ssa.Call); ok {
			return masked(v, c.result(call, v.Index))
		}
	case *ssa.Slice:
		return c.includes(v.X)
	case *ssa.Index:
		return c.includes(v.X)
	case *ssa.FieldAddr:
		// the row that a model's row embeds includes what the model's row did
		if embeds(v) {
			return c.includes(v.X)
		}
	case *ssa.UnOp:
		if v.Op != token.MUL {
			return nil
		}
		switch addr := v.X.(type) {
		case *ssa.IndexAddr:
			return c.includes(addr.X)
		case *ssa.FieldAddr:
			// rows of an included association include what its conditions did
			if _, field := association(addr); field != nil {
				if set := c.includes(addr.X); set != nil {
					return (*set)[field.Name()]
				}
			}
		}
	case *ssa.Phi:
		var set *includes
		for i, edge := range v.Edges {
			edgeSet := c.includes(edge)
			if i == 0 {
				set = edgeSet
				continue
			}
			set = set.intersect(edgeSet)
		}
		return set
	}
	return nil
}

// result returns what the rows in a call's result included. Rows from a
// function include what its fact says.
func (c *checker) result(call *ssa.Call, i int) *includes {
	method, named := tableFunc(call)
	if method == nil {
		fn := call.Call.StaticCallee()
		var fact returns
		if fn == nil || fn.Object() == nil || !c.pass.ImportObjectFact(fn.Object(), &fact) || fact.Result != i {
			return nil
		}
		return decode(fact.Includes)
	}
	if i != 0 {
		return nil
	}
	name := method.Name()
	if name == "Find" || name == "FindMany" || strings.HasPrefix(name, "FindBy") {
		args := call.Call.Args
		return c.conds(args[len(args)-1])
	}
	if returnsRows(method, named) {
		return &includes{}
	}
	return nil
}

// returned returns a fact about what the rows that the function returns
// include, when they include the same associations at each return. It's nil if
// the function doesn't return rows, the fact was already exported, or what they
// include isn't known.
func (c *checker) returned(fn *ssa.Function) *returns {
	if fn.Object() == nil || c.pass.ImportObjectFact(fn.Object(), new(returns)) {
		return nil
	}
	results := fn.Signature.Results()
	for i := range results.Len() {
		row := rowOf(results.At(i).Type())
		if row == nil || !isRow(row) {
			continue
		}
		var set *includes
		for _, block := range fn.Blocks {
			ret, ok := block.Instrs[len(block.Instrs)-1].(*ssa.Return)
			if !ok {
				continue
			}
			// a nil row (e.g. with an error) includes anything
			if k, ok := ret.Results[i].(*ssa.Const); ok && k.IsNil() {
				continue
			}
			retSet := c.includes(ret.Results[i])
			if retSet == nil {
				return nil
			}
			if set == nil {
				set = retSet
				continue
			}
			set = set.intersect(retSet)
		}
		if set == nil {
			return nil
		}
		return &returns{Result: i, Includes: encode(set)}
	}
	return nil
}

// conds returns what the variadic conditions include, or nil if they're
// dynamic (e.g. conds... or a condition in a variable)
func (c *checker) conds(v ssa.Value) *includes {
	values, ok := elements(v)
	if !ok {
		return nil
	}
	set := &includes{}
	for _, value := range values {
		switch value := value.(type) {
		case *ssa.MakeInterface:
			// other conditions like filters don't include anything
			if isInclude(value.X.Type()) {
				set = set.union(c.chain(value.X))
			}
		case *ssa.Call:
			// limits and offsets are conditions already
			if fn, _ := tableFunc(value); fn == nil {
				return nil
			}
		default:
			return nil
		}
	}
	return set
}

// chain returns what a chain of include methods includes, which starts with
// a table's Include() (e.g. org.Include().Projects().Members())
func (c *checker) chain(v ssa.Value) *includes {
	calls, ok := built(v)
	if !ok {
		return nil
	}
	set := &includes{}
	for _, call := range calls[1:] {
		args := call.Call.Args
		set = set.union(&includes{methodOf(call).Name(): c.conds(args[len(args)-1])})
	}
	return set
}

// association returns the row type and field of an association, which is a
// field of a row in a pogo client's root package that's tagged db:"-"
func association(addr *ssa.FieldAddr) (*types.Named, *types.Var) {
	pointer, ok := addr.X.Type().Underlying().(*types.Pointer)
	if !ok {
		return nil, nil
	}
	row, ok := types.Unalias(pointer.Elem()).(*types.Named)
	if !ok || !isRoot(row.Obj().Pkg()) {
		return nil, nil
	}
	fields, ok := row.Underlying().(*types.Struct)
	if !ok || reflect.StructTag(fields.Tag(addr.Field)).Get("db") != "-" {
		return nil, nil
	}
	return row, fields.Field(addr.Field)
}

// isInclude is true if the type is a pointer to an include builder, which the
// Include function of a table's package returns
func isInclude(t types.Type) bool {
	builder := rowOf(t)
	if builder == nil {
		return false
	}
	include, ok := builder.Obj().Pkg().Scope().Lookup("Include").(*types.Func)
	return ok && tableOf(builder.Obj().Pkg()) != nil && include.Signature().Results().Len() == 1 &&
		types.Identical(include.Signature().Results().At(0).Type(), t)
}

// read is true if the field's value is loaded, rather than only assigned
func read(addr *ssa.FieldAddr) bool {
	for _, ref := range *addr.Referrers() {
		if load, ok := ref.(*ssa.UnOp); ok && load.Op == token.MUL {
			return true
		}
	}
	return false
}

// masked returns what the rows found by a call included, minus what the
// function might change some other way. The same rows can be reached in more
// than one way (e.g. orgs[0].Projects twice, or a row that two rows include),
// so changes are tracked by the path from the found rows, like Projects.Lanes.
func masked(found ssa.Value, set *includes) *includes {
	if set == nil || mask(found, set, map[masking]bool{}) {
		return nil
	}
	return set
}

// masking is rows that were masked with an include set
type masking struct {
	rows ssa.Value
	set  *includes
}

// mask makes what the rows at v include unknown where the function might
// change it some other way. Associations that are assigned are included, but
// unknown. It returns true if the rows themselves might change, like when
// they're passed to a function, so all of what they include is unknown.
func mask(v ssa.Value, set *includes, seen map[masking]bool) bool {
	if seen[masking{v, set}] {
		return false
	}
	seen[masking{v, set}] = true
	for _, ref := range *v.Referrers() {
		switch ref := ref.(type) {
		case *ssa.IndexAddr, *ssa.Index, *ssa.Slice, *ssa.UnOp, *ssa.Phi:
			if mask(ref.(ssa.Value), set, seen) {
				return true
			}
		case *ssa.FieldAddr:
			// the row that a model's row embeds is the same rows
			if embeds(ref) {
				if mask(ref, set, seen) {
					return true
				}
				continue
			}
			_, field := association(ref)
			if field == nil {
				continue
			}
			if !onlyRead(ref) {
				(*set)[field.Name()] = nil
				continue
			}
			nested := (*set)[field.Name()]
			if nested == nil {
				continue
			}
			for _, load := range *ref.Referrers() {
				if mask(load.(ssa.Value), nested, seen) {
					(*set)[field.Name()] = nil
				}
			}
		case ssa.CallInstruction:
			if builtin, ok := ref.Common().Value.(*ssa.Builtin); !ok || builtin.Name() != "len" && builtin.Name() != "cap" {
				return true
			}
		case *ssa.Store, *ssa.Field, *ssa.MakeInterface, *ssa.MakeClosure, *ssa.Send, *ssa.MapUpdate, *ssa.ChangeType, *ssa.Convert:
			return true
		}
	}
	return false
}

// onlyRead is true if the field is only loaded, never assigned
func onlyRead(addr *ssa.FieldAddr) bool {
	for _, ref := range *addr.Referrers() {
		if load, ok := ref.(*ssa.UnOp); !ok || load.Op != token.MUL {
			return false
		}
	}
	return true
}
