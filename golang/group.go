package golang

import (
	"bytes"
	"errors"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"

	inflect "github.com/matthewmueller/gotext"
	"github.com/matthewmueller/pogo/internal/gotext"
	"golang.org/x/tools/go/ast/astutil"
)

// group the models in dir with the Model struct in its model.go, which has a
// field for each model that New fills in order (e.g. task.New()). It's scaffolded
// once and then yours, so later runs only add the fields of new models, follow
// renamed models and remove the fields of deleted ones. Everything else, like
// the dependencies passed to New and on to each model, is left alone. A field
// is a model's when its type is the Model of a package in dir (e.g.
// *task.Model), whatever its name.
func group(log *slog.Logger, dir, modelImport string, models []*scaffold, renamed map[*previousTable]*scaffold) error {
	file := filepath.Join(dir, "model.go")
	src, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return createGroup(log, file, modelImport, models)
	} else if err != nil {
		return err
	}
	code, err := regroup(log, dir, modelImport, src, models, renamed)
	if err != nil {
		return err
	}
	if bytes.Equal(code, src) {
		return nil
	}
	return os.WriteFile(file, code, 0644)
}

// createGroup scaffolds model.go with a field for each model. The package is
// named for the models' import path (e.g. model).
func createGroup(log *slog.Logger, file, modelImport string, models []*scaffold) error {
	pkg := path.Base(modelImport)
	if !token.IsIdentifier(pkg) {
		log.Warn("golang: skipping model.go, because the models' import path doesn't end in a package name", "import", modelImport)
		return nil
	}
	templates, err := gotext.Parse(fsys)
	if err != nil {
		return err
	}
	templates.Add(&gotext.File{
		Path:     "model.go",
		Template: "group.gotext",
		Data: &struct {
			Package string
			Import  string
			Models  []*scaffold
		}{pkg, modelImport, models},
	})
	files, err := templates.Generate()
	if err != nil {
		return err
	}
	return os.WriteFile(file, files[0].Data, 0644)
}

// regroup the existing model.go with the models. Renamed and deleted models are
// edited first, then the fields of new models are added to the result, and
// last the imports are fixed. Edits are made to the source, so comments and
// formatting stay where they are.
func regroup(log *slog.Logger, dir, modelImport string, src []byte, models []*scaffold, renamed map[*previousTable]*scaffold) ([]byte, error) {
	g, err := parseGroup(src, modelImport)
	if err != nil {
		return nil, err
	}
	if g.strct == nil {
		log.Warn("golang: leaving model.go alone, because it doesn't have a Model struct")
		return src, nil
	}
	renames := map[string]*previousTable{}
	for old := range renamed {
		renames[old.Package] = old
	}
	var edits []edit
	var removed []string
	for pkg, field := range g.fields {
		if old, ok := renames[pkg]; ok {
			edits = append(edits, g.rename(old, renamed[old])...)
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, pkg)); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		edits = append(edits, g.remove(field)...)
		removed = append(removed, modelImport+"/"+pkg)
	}
	if g, err = parseGroup(apply(src, edits), modelImport); err != nil {
		return nil, err
	}
	var fields, entries []byte
	var added []string
	for _, model := range models {
		if _, ok := g.fields[model.Package]; ok {
			continue
		}
		if g.names[model.Field] {
			log.Warn("golang: not adding a model to model.go, because its field is taken", "field", model.Field, "package", model.Package)
			continue
		}
		if other, ok := g.imported[model.Package]; ok && other != modelImport+"/"+model.Package {
			log.Warn("golang: not adding a model to model.go, because its package's name is imported", "package", model.Package, "import", other)
			continue
		}
		fields = append(fields, "\t"+model.Field+" *"+model.Package+".Model\n"...)
		entry := model.Package + ".New(),\n"
		if g.literal != nil && g.keyed() {
			entry = model.Field + ": " + entry
		}
		entries = append(entries, "\t"+entry...)
		added = append(added, modelImport+"/"+model.Package)
	}
	if len(added) > 0 {
		edits = []edit{g.insert(g.strct.Fields.Closing, nil, fields)}
		if g.literal == nil {
			log.Warn("golang: added models to the Model struct in model.go, but New doesn't have a Model{...} to add them to", "packages", added)
		} else {
			edits = append(edits, g.insert(g.literal.Rbrace, g.literal.Elts, entries))
		}
		if g, err = parseGroup(apply(g.src, edits), modelImport); err != nil {
			return nil, err
		}
	}
	for _, importPath := range removed {
		astutil.DeleteImport(g.fset, g.file, importPath)
	}
	for _, importPath := range added {
		astutil.AddImport(g.fset, g.file, importPath)
	}
	code := new(bytes.Buffer)
	if err := format.Node(code, g.fset, g.file); err != nil {
		return nil, err
	}
	return code.Bytes(), nil
}

// groupFile is a parsed model.go
type groupFile struct {
	modelImport string // import path of the models' directory
	src         []byte
	fset        *token.FileSet
	file        *ast.File
	imported    map[string]string     // import paths by the names they're imported as
	models      map[string]string     // packages of the models by the names they're imported as
	fields      map[string]*ast.Field // fields of the models by their package
	names       map[string]bool       // names of every field
	strct       *ast.StructType       // the Model struct, if there is one
	literal     *ast.CompositeLit     // the Model{...} in New, if there is one
}

// parseGroup parses model.go, whose models are imported from modelImport
func parseGroup(src []byte, modelImport string) (*groupFile, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "model.go", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	g := &groupFile{modelImport: modelImport, src: src, fset: fset, file: file, imported: map[string]string{}, models: map[string]string{}, fields: map[string]*ast.Field{}, names: map[string]bool{}}
	for _, spec := range file.Imports {
		value, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		name := path.Base(value)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		g.imported[name] = value
		if path.Dir(value) == modelImport {
			g.models[name] = path.Base(value)
		}
	}
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				if spec, ok := spec.(*ast.TypeSpec); ok && spec.Name.Name == "Model" {
					g.strct, _ = spec.Type.(*ast.StructType)
				}
			}
		case *ast.FuncDecl:
			if decl.Recv != nil || decl.Name.Name != "New" || decl.Body == nil {
				continue
			}
			ast.Inspect(decl.Body, func(node ast.Node) bool {
				if literal, ok := node.(*ast.CompositeLit); ok && g.literal == nil {
					if ident, ok := literal.Type.(*ast.Ident); ok && ident.Name == "Model" {
						g.literal = literal
					}
				}
				return g.literal == nil
			})
		}
	}
	if g.strct == nil {
		return g, nil
	}
	for _, field := range g.strct.Fields.List {
		for _, name := range field.Names {
			g.names[name.Name] = true
		}
		if pkg, ok := g.model(field.Type); ok && len(field.Names) == 1 {
			g.fields[pkg] = field
		}
	}
	return g, nil
}

// model returns the package of a model's type (e.g. *task.Model is task)
func (g *groupFile) model(t ast.Expr) (string, bool) {
	if star, ok := t.(*ast.StarExpr); ok {
		t = star.X
	}
	selector, ok := t.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Model" {
		return "", false
	}
	x, ok := selector.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	pkg, ok := g.models[x.Name]
	return pkg, ok
}

// keyed is true if the Model{...} in New names its fields (e.g. Tasks:
// task.New()). Otherwise its values are in the order of the fields, unless it's
// empty and the struct has your fields, whose values would be missing.
func (g *groupFile) keyed() bool {
	if len(g.literal.Elts) > 0 {
		_, ok := g.literal.Elts[0].(*ast.KeyValueExpr)
		return ok
	}
	return len(g.strct.Fields.List) > len(g.fields)
}

// entry returns the element of the Model{...} in New that sets the field,
// which is the one with its name or else the one in its position
func (g *groupFile) entry(field *ast.Field) ast.Expr {
	if g.literal == nil {
		return nil
	}
	if g.keyed() {
		for _, elt := range g.literal.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				if key, ok := kv.Key.(*ast.Ident); ok && key.Name == field.Names[0].Name {
					return kv
				}
			}
		}
		return nil
	}
	i := 0
	for _, f := range g.strct.Fields.List {
		if f == field {
			break
		}
		i += max(len(f.Names), 1)
	}
	if len(g.literal.Elts) != g.strct.Fields.NumFields() {
		return nil
	}
	return g.literal.Elts[i]
}

// rename the import of the old model's package and its uses to the model's
// package. Its field is renamed too while it's named for the old model (e.g.
// Tasks), along with its key, and the args passed to its New are kept.
func (g *groupFile) rename(old *previousTable, model *scaffold) []edit {
	var edits []edit
	for _, spec := range g.file.Imports {
		if g.models[g.name(spec)] != old.Package {
			continue
		}
		edits = append(edits, g.replace(spec.Path, strconv.Quote(g.modelImport+"/"+model.Package)))
		if spec.Name != nil {
			continue
		}
		ast.Inspect(g.file, func(node ast.Node) bool {
			if selector, ok := node.(*ast.SelectorExpr); ok {
				if x, ok := selector.X.(*ast.Ident); ok && x.Name == old.Package {
					edits = append(edits, g.replace(x, model.Package))
				}
			}
			return true
		})
	}
	field := g.fields[old.Package]
	if name := field.Names[0]; name.Name == inflect.Plural(old.Row) && !g.names[model.Field] {
		edits = append(edits, g.replace(name, model.Field))
		if kv, ok := g.entry(field).(*ast.KeyValueExpr); ok {
			edits = append(edits, g.replace(kv.Key, model.Field))
		}
	}
	return edits
}

// name that the import is used by
func (g *groupFile) name(spec *ast.ImportSpec) string {
	if spec.Name != nil {
		return spec.Name.Name
	}
	value, _ := strconv.Unquote(spec.Path.Value)
	return path.Base(value)
}

// remove the field of a deleted model, along with its doc comment and its entry
func (g *groupFile) remove(field *ast.Field) []edit {
	start := field.Pos()
	if field.Doc != nil {
		start = field.Doc.Pos()
	}
	edits := []edit{g.removal(start, field.End())}
	if entry := g.entry(field); entry != nil {
		edits = append(edits, g.removal(entry.Pos(), entry.End()))
	}
	return edits
}

// replace the node's source with the text
func (g *groupFile) replace(node ast.Node, text string) edit {
	return edit{g.offset(node.Pos()), g.offset(node.End()), []byte(text)}
}

// removal of the source from start to end, along with its separator and its
// line comment. When it's alone on its lines, the lines are removed.
func (g *groupFile) removal(start, end token.Pos) edit {
	from, to := g.offset(start), g.offset(end)
	to += len(g.src[to:]) - len(bytes.TrimLeft(g.src[to:], " \t"))
	if to < len(g.src) && (g.src[to] == ',' || g.src[to] == ';') {
		to++
		to += len(g.src[to:]) - len(bytes.TrimLeft(g.src[to:], " \t"))
	}
	if bytes.HasPrefix(g.src[to:], []byte("//")) {
		if newline := bytes.IndexByte(g.src[to:], '\n'); newline >= 0 {
			to += newline
		} else {
			to = len(g.src)
		}
	}
	line := bytes.LastIndexByte(g.src[:from], '\n') + 1
	if len(bytes.TrimSpace(g.src[line:from])) == 0 && (to == len(g.src) || g.src[to] == '\n') {
		return edit{line, min(to+1, len(g.src)), nil}
	}
	return edit{from, to, nil}
}

// offset of the position in the source
func (g *groupFile) offset(pos token.Pos) int {
	return g.fset.Position(pos).Offset
}

// edit replaces the source from start to end with the text
type edit struct {
	start, end int
	text       []byte
}

// insert lines before the closing brace of a struct or a composite literal,
// whose last element needs a comma before them
func (g *groupFile) insert(closing token.Pos, elts []ast.Expr, lines []byte) edit {
	at := g.offset(closing)
	if line := bytes.LastIndexByte(g.src[:at], '\n') + 1; len(bytes.TrimSpace(g.src[line:at])) == 0 {
		return edit{line, line, lines}
	}
	text := append([]byte("\n"), lines...)
	if len(elts) > 0 && !bytes.Contains(g.src[g.offset(elts[len(elts)-1].End()):at], []byte(",")) {
		text = append([]byte(","), text...)
	}
	return edit{at, at, text}
}

// apply the edits, which don't overlap, to the source
func apply(src []byte, edits []edit) []byte {
	slices.SortFunc(edits, func(a, b edit) int { return b.start - a.start })
	out := slices.Clone(src)
	for _, e := range edits {
		out = slices.Concat(out[:e.start], e.text, out[e.end:])
	}
	return out
}
