package pogo_test

import (
	"testing"

	"github.com/matthewmueller/diff"
	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/types"
)

// quotes in enum labels are doubled, and each line of a comment is commented
func TestCatalogString(t *testing.T) {
	tableComment, columnComment := "people\nwho visit", "the name\nthey use"
	catalog := &pogo.Catalog{
		Enums: []*types.Enum{{Schema: "public", Name: "names", Values: []string{"O'Brien"}}},
		Tables: []*pogo.Table{{
			Schema:  "public",
			Name:    "visitors",
			Comment: &tableComment,
			Columns: []*pogo.Column{{Name: "name", Type: &types.String{}, Comment: &columnComment}},
		}},
	}
	diff.TestString(t, catalog.String(), `-- enums
create type public.names as enum ('O''Brien');

-- tables
-- people
-- who visit
create table public.visitors (
  -- the name
  -- they use
  name text not null
);
`)
}
