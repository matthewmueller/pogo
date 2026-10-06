// Package lint reports pogo association fields that are read from rows that
// didn't include them, which are always nil
package lint

import (
	"go/token"
	"go/types"
	"maps"
	"reflect"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/buildssa"
	"golang.org/x/tools/go/ssa"
)

// Analyzer reports reads of association fields from rows that didn't include
// them. It only reports when it knows where the rows came from and what they
// included, so it's silent about rows from parameters, dynamic conditions and
// rows that might be loaded some other way.
var Analyzer = &analysis.Analyzer{
	Name:      "pogo",
	Doc:       "reports pogo association fields read from rows that didn't include them",
	Requires:  []*analysis.Analyzer{buildssa.Analyzer},
	FactTypes: []analysis.Fact{new(returns)},
	Run:       run,
}

func run(pass *analysis.Pass) (any, error) {
	funcs := pass.ResultOf[buildssa.Analyzer].(*buildssa.SSA).SrcFuncs
	// export what each function's rows include until there's nothing new, since
	// functions can return the rows of functions after them
	for exported := true; exported; {
		exported = false
		for _, fn := range funcs {
			if fact := (&checker{pass: pass, sets: map[ssa.Value]*includes{}}).returned(fn); fact != nil {
				pass.ExportObjectFact(fn.Object(), fact)
				exported = true
			}
		}
	}
	ignored := ignores(pass)
	for _, fn := range funcs {
		c := &checker{pass: pass, sets: map[ssa.Value]*includes{}, ignored: ignored}
		for _, block := range fn.Blocks {
			for _, instr := range block.Instrs {
				if addr, ok := instr.(*ssa.FieldAddr); ok {
					c.check(addr)
				}
			}
		}
	}
	return nil, nil
}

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

// checker checks the association fields read in a function
type checker struct {
	pass    *analysis.Pass
	sets    map[ssa.Value]*includes // what each row or slice of rows included
	ignored map[line]bool           // lines that //pogo:ignore comments ignore
}

// line in a file
type line struct {
	file string
	line int
}

// ignores returns the lines that //pogo:ignore comments ignore, which are their
// own line and the line after, so the comment can end the line or go above it.
// Anything after the directive is the reason (e.g. //pogo:ignore asserting nil).
func ignores(pass *analysis.Pass) map[line]bool {
	ignored := map[line]bool{}
	for _, file := range pass.Files {
		for _, group := range file.Comments {
			for _, comment := range group.List {
				if directive, _, _ := strings.Cut(comment.Text, " "); directive != "//pogo:ignore" {
					continue
				}
				pos := pass.Fset.Position(comment.Slash)
				ignored[line{pos.Filename, pos.Line}] = true
				ignored[line{pos.Filename, pos.Line + 1}] = true
			}
		}
	}
	return ignored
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
	if pos := c.pass.Fset.Position(addr.Pos()); c.ignored[line{pos.Filename, pos.Line}] {
		return
	}
	c.pass.Reportf(addr.Pos(), "pogo: %s.%s wasn't included, so it's nil: include it with %s.Include().%s()",
		row.Obj().Name(), field.Name(), table(row), field.Name())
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
	method, named := tableMethod(call)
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
		if row == nil || includeOf(row) == nil {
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
	if k, ok := v.(*ssa.Const); ok && k.IsNil() {
		return &includes{}
	}
	slice, ok := v.(*ssa.Slice)
	if !ok {
		return nil
	}
	array, ok := slice.X.(*ssa.Alloc)
	if !ok {
		return nil
	}
	set := &includes{}
	for _, ref := range *array.Referrers() {
		elem, ok := ref.(*ssa.IndexAddr)
		if !ok {
			continue
		}
		for _, ref := range *elem.Referrers() {
			store, ok := ref.(*ssa.Store)
			if !ok {
				continue
			}
			iface, ok := store.Val.(*ssa.MakeInterface)
			if !ok {
				return nil
			}
			// other conditions like filters don't include anything
			if !isInclude(iface.X.Type()) {
				continue
			}
			set = set.union(c.chain(iface.X))
		}
	}
	return set
}

// chain returns what a chain of include methods includes, which starts with
// a table's Include() (e.g. Orgs.Include().Projects().Members()). The include
// builder is changed by its methods, so each link must only be used by the
// next one, or what it includes isn't known.
func (c *checker) chain(v ssa.Value) *includes {
	call, ok := v.(*ssa.Call)
	if !ok || len(*call.Referrers()) != 1 {
		return nil
	}
	fn := call.Call.StaticCallee()
	if fn == nil || fn.Object() == nil {
		return nil
	}
	if fn.Object().Name() == "Include" {
		return &includes{}
	}
	args := call.Call.Args
	set := c.chain(args[0])
	if set == nil {
		return nil
	}
	return set.union(&includes{fn.Object().Name(): c.conds(args[len(args)-1])})
}

// association returns the row type and field of an association, which is a
// field tagged db:"-" that the row's include builder has a method for
func association(addr *ssa.FieldAddr) (*types.Named, *types.Var) {
	pointer, ok := addr.X.Type().Underlying().(*types.Pointer)
	if !ok {
		return nil, nil
	}
	row, ok := types.Unalias(pointer.Elem()).(*types.Named)
	if !ok {
		return nil, nil
	}
	fields, ok := row.Underlying().(*types.Struct)
	if !ok || reflect.StructTag(fields.Tag(addr.Field)).Get("db") != "-" {
		return nil, nil
	}
	field := fields.Field(addr.Field)
	include := includeOf(row)
	if include == nil {
		return nil, nil
	}
	if method, _, _ := types.LookupFieldOrMethod(include, true, include.Obj().Pkg(), field.Name()); method == nil {
		return nil, nil
	}
	return row, field
}

// includeOf returns the include builder of the row's table (e.g. OrgsInclude
// for Org), which is the result of the table's Include method
func includeOf(row *types.Named) *types.Named {
	table := tableOf(row)
	if table == nil {
		return nil
	}
	method, _, _ := types.LookupFieldOrMethod(table.Type(), false, row.Obj().Pkg(), "Include")
	fn, ok := method.(*types.Func)
	if !ok || fn.Signature().Results().Len() != 1 {
		return nil
	}
	pointer, ok := fn.Signature().Results().At(0).Type().(*types.Pointer)
	if !ok {
		return nil
	}
	named, _ := types.Unalias(pointer.Elem()).(*types.Named)
	return named
}

// tableOf returns the table value whose rows are the row type, which is a
// package-level variable with a FindMany method that returns them
func tableOf(row *types.Named) *types.Var {
	scope := row.Obj().Pkg().Scope()
	for _, name := range scope.Names() {
		v, ok := scope.Lookup(name).(*types.Var)
		if !ok {
			continue
		}
		method, _, _ := types.LookupFieldOrMethod(v.Type(), false, v.Pkg(), "FindMany")
		if fn, ok := method.(*types.Func); ok && returnsRows(fn, row) {
			return v
		}
	}
	return nil
}

// table is the name of the row's table value for messages (e.g. pogo.Orgs)
func table(row *types.Named) string {
	if table := tableOf(row); table != nil {
		return table.Pkg().Name() + "." + table.Name()
	}
	return row.Obj().Name()
}

// tableMethod returns the method of a table that's called and the table's row
// type, or nil if the call isn't to a table's method
func tableMethod(call *ssa.Call) (*types.Func, *types.Named) {
	fn := call.Call.StaticCallee()
	if fn == nil {
		return nil, nil
	}
	method, ok := fn.Object().(*types.Func)
	if !ok || method.Signature().Recv() == nil {
		return nil, nil
	}
	recv, ok := types.Unalias(method.Signature().Recv().Type()).(*types.Named)
	if !ok {
		return nil, nil
	}
	findMany, _, _ := types.LookupFieldOrMethod(recv, false, recv.Obj().Pkg(), "FindMany")
	finder, ok := findMany.(*types.Func)
	if !ok {
		return nil, nil
	}
	row := rowOf(finder.Signature().Results().At(0).Type())
	if row == nil {
		return nil, nil
	}
	return method, row
}

// returnsRows is true if the method's first result is the row or rows
func returnsRows(fn *types.Func, row *types.Named) bool {
	results := fn.Signature().Results()
	return results.Len() > 0 && rowOf(results.At(0).Type()) == row
}

// rowOf returns the row type of *Row or []*Row
func rowOf(t types.Type) *types.Named {
	if slice, ok := t.(*types.Slice); ok {
		t = slice.Elem()
	}
	pointer, ok := t.(*types.Pointer)
	if !ok {
		return nil
	}
	row, _ := types.Unalias(pointer.Elem()).(*types.Named)
	return row
}

// isInclude is true if the type is a pointer to an include builder, which a
// table's Include method returns
func isInclude(t types.Type) bool {
	row := rowOf(t)
	if row == nil {
		return false
	}
	scope := row.Obj().Pkg().Scope()
	for _, name := range scope.Names() {
		v, ok := scope.Lookup(name).(*types.Var)
		if !ok {
			continue
		}
		method, _, _ := types.LookupFieldOrMethod(v.Type(), false, v.Pkg(), "Include")
		if fn, ok := method.(*types.Func); ok && returnsRows(fn, row) {
			return true
		}
	}
	return false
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
