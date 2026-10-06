// Package gotext generates files from a set of embedded .gotext templates
package gotext

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/matthewmueller/pogo"
	"golang.org/x/sync/errgroup"
)

// Parse the *.gotext templates in fsys
func Parse(fsys fs.FS) (*Templates, error) {
	tpl, err := template.ParseFS(fsys, "*.gotext")
	if err != nil {
		return nil, fmt.Errorf("gotext: unable to parse: %w", err)
	}
	return &Templates{tpl: tpl}, nil
}

// Templates are parsed templates along with the files to generate from them
type Templates struct {
	tpl   *template.Template
	files []*File
}

// File to generate by executing Template with Data
type File struct {
	Path     string
	Template string
	Data     any
}

// Add a file to generate
func (t *Templates) Add(file *File) {
	t.files = append(t.files, file)
}

// Generate the files in parallel. Go files are formatted and an error is
// returned if a top-level identifier is declared more than once in a package.
func (t *Templates) Generate() ([]*pogo.File, error) {
	paths := make(map[string]bool, len(t.files))
	for _, f := range t.files {
		if paths[f.Path] {
			return nil, fmt.Errorf("pogo: %s is generated more than once", f.Path)
		}
		paths[f.Path] = true
	}
	files := make([]*pogo.File, len(t.files))
	decls := make([][]string, len(t.files))
	eg := new(errgroup.Group)
	for i, f := range t.files {
		eg.Go(func() error {
			buf := new(bytes.Buffer)
			if err := t.tpl.ExecuteTemplate(buf, f.Template, f.Data); err != nil {
				return fmt.Errorf("gotext: unable to generate %s: %w", f.Path, err)
			}
			code := buf.Bytes()
			if filepath.Ext(f.Path) == ".go" {
				fset := token.NewFileSet()
				file, err := parser.ParseFile(fset, f.Path, code, parser.ParseComments|parser.SkipObjectResolution)
				if err != nil {
					return fmt.Errorf("gotext: unable to parse %s: %w\n\n%s", f.Path, err, code)
				}
				formatted := new(bytes.Buffer)
				if err := format.Node(formatted, fset, file); err != nil {
					return fmt.Errorf("gotext: unable to format %s: %w", f.Path, err)
				}
				code = formatted.Bytes()
				decls[i] = declarations(file)
			}
			files[i] = &pogo.File{
				Path: f.Path,
				Data: code,
			}
			return nil
		})
	}
	if err := eg.Wait(); err != nil {
		return nil, err
	}
	if err := conflicts(files, decls); err != nil {
		return nil, err
	}
	return files, nil
}

// conflicts returns an error for each top-level identifier or method that's
// declared more than once in a package. decls[i] are the declarations in files[i].
func conflicts(files []*pogo.File, decls [][]string) error {
	declared := map[string]string{}
	conflicting := map[string]bool{}
	var errs []error
	// check identifiers before methods to skip the methods of conflicting types
	for _, methods := range []bool{false, true} {
		for i, file := range files {
			// files in the same directory share a package
			dir := filepath.Dir(file.Path)
			for _, name := range decls[i] {
				recv, _, isMethod := strings.Cut(name, ".")
				if isMethod != methods || isMethod && conflicting[filepath.Join(dir, recv)] {
					continue
				}
				key := filepath.Join(dir, name)
				if path, ok := declared[key]; ok {
					conflicting[key] = true
					if path == file.Path {
						errs = append(errs, fmt.Errorf("pogo: %s is declared twice in %s", name, path))
						continue
					}
					errs = append(errs, fmt.Errorf("pogo: %s is declared in both %s and %s", name, path, file.Path))
					continue
				}
				declared[key] = file.Path
			}
		}
	}
	return errors.Join(errs...)
}

// declarations returns the names of the file's top-level identifiers and methods
func declarations(file *ast.File) (names []string) {
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if decl.Recv == nil {
				if decl.Name.Name != "init" {
					names = append(names, decl.Name.Name)
				}
				continue
			}
			// methods are namespaced by their receiver (e.g. Type.Method)
			recv := decl.Recv.List[0].Type
			if star, ok := recv.(*ast.StarExpr); ok {
				recv = star.X
			}
			if ident, ok := recv.(*ast.Ident); ok {
				names = append(names, ident.Name+"."+decl.Name.Name)
			}
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				switch spec := spec.(type) {
				case *ast.TypeSpec:
					names = append(names, spec.Name.Name)
				case *ast.ValueSpec:
					for _, name := range spec.Names {
						if name.Name != "_" {
							names = append(names, name.Name)
						}
					}
				}
			}
		}
	}
	return names
}
