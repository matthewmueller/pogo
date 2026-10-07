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
	ignored, tables := ignores(pass), tables(pass.Pkg)
	for _, fn := range funcs {
		c := &checker{pass: pass, sets: map[ssa.Value]*includes{}, ignored: ignored, tables: tables}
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
	sets    map[ssa.Value]*includes         // what each row or slice of rows included
	ignored map[line]bool                   // lines that //pogo:ignore comments ignore
	tables  map[*types.Named]*types.Package // table packages by their row type, for messages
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

// tableOf returns the row type of a table's package, whose FindMany function
// returns its rows, or nil if the package isn't a table's
func tableOf(pkg *types.Package) *types.Named {
	if pkg == nil {
		return nil
	}
	fn, ok := pkg.Scope().Lookup("FindMany").(*types.Func)
	if !ok || fn.Signature().Results().Len() == 0 {
		return nil
	}
	row := rowOf(fn.Signature().Results().At(0).Type())
	if row == nil || !isRoot(row.Obj().Pkg()) {
		return nil
	}
	return row
}

// isRoot is true if the package is the root package of a pogo client, which
// has the rows and the generic builders of the table packages
func isRoot(pkg *types.Package) bool {
	if pkg == nil {
		return false
	}
	includes, ok := pkg.Scope().Lookup("Includes").(*types.TypeName)
	if !ok {
		return false
	}
	named, ok := includes.Type().(*types.Named)
	return ok && named.TypeParams().Len() == 1 && pkg.Scope().Lookup("IsNotFound") != nil
}

// tables are the table packages that the package imports, directly or not,
// by their row type
func tables(pkg *types.Package) map[*types.Named]*types.Package {
	tables := map[*types.Named]*types.Package{}
	seen := map[*types.Package]bool{}
	var visit func(pkg *types.Package)
	visit = func(pkg *types.Package) {
		if seen[pkg] {
			return
		}
		seen[pkg] = true
		if row := tableOf(pkg); row != nil {
			tables[row] = pkg
		}
		for _, imported := range pkg.Imports() {
			visit(imported)
		}
	}
	visit(pkg)
	return tables
}

// table is the name of the row's table package for messages (e.g. org). It's
// the imported package whose functions find the rows, or else the row's name
// in lowercase, which the package is named unless that's reserved.
func (c *checker) table(row *types.Named) string {
	if pkg, ok := c.tables[row]; ok {
		return pkg.Name()
	}
	return strings.ToLower(row.Obj().Name())
}

// tableFunc returns the function of a table's package that's called and the
// table's row type, or nil if the call isn't to one. The methods of its Model
// are its functions too, like when a model embeds it (e.g. m.FindMany).
func tableFunc(call *ssa.Call) (*types.Func, *types.Named) {
	fn := funcOf(call)
	if fn == nil {
		return nil, nil
	}
	if recv := fn.Signature().Recv(); recv != nil && !isModel(recv.Type()) {
		return nil, nil
	}
	row := tableOf(fn.Pkg())
	if row == nil {
		return nil, nil
	}
	return fn, row
}

// isModel is true if the type is named Model, which in a table's package has
// the package's functions as methods
func isModel(t types.Type) bool {
	if pointer, ok := t.(*types.Pointer); ok {
		t = pointer.Elem()
	}
	named, ok := types.Unalias(t).(*types.Named)
	return ok && named.Origin().Obj().Name() == "Model"
}

// argsOf a call to a table's function, without the receiver of a Model's
// method, so they line up with the function's (e.g. ctx, db, input)
func argsOf(call *ssa.Call) []ssa.Value {
	if methodOf(call) != nil {
		return call.Call.Args[1:]
	}
	return call.Call.Args
}

// funcOf returns the function or method that's called, or nil if it isn't
// known when checking
func funcOf(call *ssa.Call) *types.Func {
	fn := call.Call.StaticCallee()
	if fn == nil {
		return nil
	}
	called, _ := fn.Object().(*types.Func)
	return called
}

// methodOf returns the method that's called, or nil if the call isn't to a
// method that's known when checking
func methodOf(call *ssa.Call) *types.Func {
	method := funcOf(call)
	if method == nil || method.Signature().Recv() == nil {
		return nil
	}
	return method
}

// built returns the calls that built a builder, from the table's function
// that started it to the last one (e.g. project.New().OrgID(1).Slug("api")). A
// builder is changed by its methods, so each call must only be used by the
// next one, or what the builder holds isn't known.
func built(v ssa.Value) ([]*ssa.Call, bool) {
	var calls []*ssa.Call
	for {
		call, ok := v.(*ssa.Call)
		if !ok || len(*call.Referrers()) != 1 {
			return nil, false
		}
		calls = append(calls, call)
		if fn, _ := tableFunc(call); fn != nil {
			slices.Reverse(calls)
			return calls, true
		}
		if methodOf(call) == nil {
			return nil, false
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

// returnsRows is true if the function's first result is the row or rows, or
// a model's rows that embed them
func returnsRows(fn *types.Func, row *types.Named) bool {
	results := fn.Signature().Results()
	if results.Len() == 0 {
		return false
	}
	result := rowOf(results.At(0).Type())
	return result != nil && (result == row || embedded(result) == row)
}

// isRow is true if the type is a row of a pogo client, or a model's row that
// embeds one
func isRow(t *types.Named) bool {
	return isRoot(t.Obj().Pkg()) || embedded(t) != nil
}

// embedded returns the row of a pogo client that the struct embeds, like a
// model's row does (e.g. struct{ org.Org }), or nil if it doesn't
func embedded(t *types.Named) *types.Named {
	fields, ok := t.Underlying().(*types.Struct)
	if !ok {
		return nil
	}
	for field := range fields.Fields() {
		named, ok := types.Unalias(field.Type()).(*types.Named)
		if !field.Anonymous() || !ok {
			continue
		}
		if isRoot(named.Obj().Pkg()) {
			return named
		}
		if row := embedded(named); row != nil {
			return row
		}
	}
	return nil
}

// embeds is true if the field is the row that a model's row embeds, so the
// field's rows are the model's rows
func embeds(addr *ssa.FieldAddr) bool {
	pointer, ok := addr.X.Type().Underlying().(*types.Pointer)
	if !ok {
		return false
	}
	fields, ok := pointer.Elem().Underlying().(*types.Struct)
	if !ok {
		return false
	}
	field := fields.Field(addr.Field)
	named, ok := types.Unalias(field.Type()).(*types.Named)
	return field.Anonymous() && ok && isRow(named)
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
