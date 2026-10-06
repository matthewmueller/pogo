// Package lint reports mistakes in code that uses a pogo client: association
// fields read from rows that didn't include them, which are always nil, and
// calls that return an error or pick arbitrary rows
package lint

import (
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/buildssa"
	"golang.org/x/tools/go/ssa"
)

// Analyzer reports:
//   - reads of association fields from rows that didn't include them
//   - updates and deletes whose filter doesn't have a condition
//   - updates whose input doesn't set a column
//   - upserts whose input doesn't set the columns of their key
//   - offsets without an order, and limits without an order in an include
//
// It only reports what it knows, so it's silent about rows from parameters,
// dynamic conditions, builders that are changed across statements and rows
// that might be loaded some other way. A //pogo:ignore comment ignores its line
// and the line after.
var Analyzer = &analysis.Analyzer{
	Name:      "pogo",
	Doc:       "reports mistakes in code that uses a pogo client",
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
				switch instr := instr.(type) {
				case *ssa.FieldAddr:
					c.check(instr)
				case *ssa.Call:
					c.call(instr)
				}
			}
		}
	}
	return nil, nil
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
	method := methodOf(call)
	if method == nil {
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

// methodOf returns the method that's called, or nil if the call isn't to a
// method that's known when checking
func methodOf(call *ssa.Call) *types.Func {
	fn := call.Call.StaticCallee()
	if fn == nil {
		return nil
	}
	method, ok := fn.Object().(*types.Func)
	if !ok || method.Signature().Recv() == nil {
		return nil
	}
	return method
}

// built returns the calls that built a builder, from the table's method that
// started it to the last one (e.g. Projects.New().OrgID(1).Slug("api")). A
// builder is changed by its methods, so each call must only be used by the
// next one, or what the builder holds isn't known.
func built(v ssa.Value) ([]*ssa.Call, bool) {
	var calls []*ssa.Call
	for {
		call, ok := v.(*ssa.Call)
		if !ok || len(*call.Referrers()) != 1 || methodOf(call) == nil {
			return nil, false
		}
		calls = append(calls, call)
		if method, _ := tableMethod(call); method != nil {
			slices.Reverse(calls)
			return calls, true
		}
		v = call.Call.Args[0]
	}
}

// elements returns the values passed to a variadic parameter, or false if
// they're spread from a slice (e.g. conds...)
func elements(v ssa.Value) ([]ssa.Value, bool) {
	if k, ok := v.(*ssa.Const); ok && k.IsNil() {
		return nil, true
	}
	slice, ok := v.(*ssa.Slice)
	if !ok {
		return nil, false
	}
	array, ok := slice.X.(*ssa.Alloc)
	if !ok {
		return nil, false
	}
	var values []ssa.Value
	for _, ref := range *array.Referrers() {
		elem, ok := ref.(*ssa.IndexAddr)
		if !ok {
			continue
		}
		for _, ref := range *elem.Referrers() {
			if store, ok := ref.(*ssa.Store); ok {
				values = append(values, store.Val)
			}
		}
	}
	return values, true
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
