package gotext_test

import (
	"testing"
	"testing/fstest"

	"github.com/matryer/is"
	"github.com/matthewmueller/pogo/internal/gotext"
)

func parse(t testing.TB) *gotext.Templates {
	t.Helper()
	is := is.New(t)
	templates, err := gotext.Parse(fstest.MapFS{
		"type.gotext": {Data: []byte("package {{ .Package }}\ntype {{ .Name }} struct{}\n")},
	})
	is.NoErr(err)
	return templates
}

func TestGenerateFormats(t *testing.T) {
	is := is.New(t)
	templates := parse(t)
	templates.Add(&gotext.File{Path: "a.go", Template: "type.gotext", Data: map[string]string{"Package": "pogo", "Name": "A"}})
	files, err := templates.Generate()
	is.NoErr(err)
	is.Equal(len(files), 1)
	is.Equal(files[0].Path, "a.go")
	is.Equal(string(files[0].Data), "package pogo\n\ntype A struct{}\n")
}

func TestGenerateConflict(t *testing.T) {
	is := is.New(t)
	templates := parse(t)
	templates.Add(&gotext.File{Path: "a.go", Template: "type.gotext", Data: map[string]string{"Package": "pogo", "Name": "A"}})
	templates.Add(&gotext.File{Path: "b.go", Template: "type.gotext", Data: map[string]string{"Package": "pogo", "Name": "A"}})
	_, err := templates.Generate()
	is.True(err != nil)
	is.Equal(err.Error(), "pogo: A is declared in both a.go and b.go")
}

func TestGenerateSeparatePackages(t *testing.T) {
	is := is.New(t)
	templates := parse(t)
	templates.Add(&gotext.File{Path: "a/a.go", Template: "type.gotext", Data: map[string]string{"Package": "a", "Name": "A"}})
	templates.Add(&gotext.File{Path: "b/b.go", Template: "type.gotext", Data: map[string]string{"Package": "b", "Name": "A"}})
	_, err := templates.Generate()
	is.NoErr(err)
}
