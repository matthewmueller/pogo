// Package gotext generates files from a set of embedded .gotext templates
package gotext

import (
	"bytes"
	"fmt"
	"go/format"
	"io/fs"
	"path/filepath"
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

// Generate the files in parallel. Go files are formatted.
func (t *Templates) Generate() ([]*pogo.File, error) {
	files := make([]*pogo.File, len(t.files))
	eg := new(errgroup.Group)
	for i, f := range t.files {
		eg.Go(func() error {
			buf := new(bytes.Buffer)
			if err := t.tpl.ExecuteTemplate(buf, f.Template, f.Data); err != nil {
				return fmt.Errorf("gotext: unable to generate %s: %w", f.Path, err)
			}
			code := buf.Bytes()
			if filepath.Ext(f.Path) == ".go" {
				formatted, err := format.Source(code)
				if err != nil {
					return fmt.Errorf("gotext: unable to format %s: %w\n\n%s", f.Path, err, code)
				}
				code = formatted
			}
			files[i] = &pogo.File{Path: f.Path, Data: code}
			return nil
		})
	}
	if err := eg.Wait(); err != nil {
		return nil, err
	}
	return files, nil
}
