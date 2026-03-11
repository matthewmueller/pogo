package template

import (
	"bytes"
	"io/fs"
	"strings"
	"text/template"

	"github.com/matthewmueller/pogo"
)

// MustParse panics if unable to parse
func MustParse(fsys fs.FS) Templates {
	template, err := Parse(fsys)
	if err != nil {
		panic(err)
	}
	return template
}

// Parse parses Go code
func Parse(fsys fs.FS) (Templates, error) {
	ts := Templates{}
	fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		tpl, err := parseFile(path, string(data))
		if err != nil {
			return err
		}
		ts[path] = tpl
		return nil
	})
	return ts, nil
}

type Templates map[string]*Template

func (ts Templates) Generate(schema *pogo.Schema) (files []*pogo.File, err error) {
	// TODO: run in parallel
	for name, tpl := range ts {
		data, err := tpl.Generate(schema)
		if err != nil {
			return nil, err
		}
		files = append(files, &pogo.File{
			Path: strings.TrimSuffix(name, ".gotext"),
			Data: data,
		})
	}
	return files, nil
}

// Parse parses Go code
func parseFile(name, code string) (*Template, error) {
	tpl, err := template.New(name).Parse(code)
	if err != nil {
		return nil, err
	}
	return &Template{tpl}, nil
}

// Template struct
type Template struct {
	tpl *template.Template
}

// Generate the code
func (t *Template) Generate(schema *pogo.Schema) ([]byte, error) {
	buf := new(bytes.Buffer)
	if err := t.tpl.Execute(buf, schema); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
