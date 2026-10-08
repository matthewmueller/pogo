package sqlite_test

// These tests are ported from pogo v1's internal/sqlite/generate_test.go to
// check that the generated code is at feature parity. v1 added a rowid column
// to tables without a primary key, so those cases use blogs.id instead.
// Expectations are v1's JSON, except that columns v1's tables didn't have are
// left out by omitzero.

import (
	"encoding/json"
	"testing"

	"github.com/matryer/is"
	"github.com/matthewmueller/diff"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/blog"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/document"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/migrate"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/post"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/ranking"
	"github.com/matthewmueller/pogo/golang/internal/sqlite/internal/pogo/variable"
)

// seed a new test database with the SQL
func seed(t testing.TB, sql string) *testDB {
	t.Helper()
	is := is.New(t)
	db := connect(t)
	if sql != "" {
		_, err := db.ExecContext(t.Context(), sql)
		is.NoErr(err)
	}
	db.queries = nil
	return db
}

// equalJSON checks that actual marshals to the expected JSON, ignoring key order
func equalJSON(t testing.TB, actual any, expect string) {
	t.Helper()
	is := is.New(t)
	normalize := func(data []byte) string {
		var v any
		is.NoErr(json.Unmarshal(data, &v))
		out, err := json.Marshal(v)
		is.NoErr(err)
		return string(out)
	}
	data, err := json.Marshal(actual)
	is.NoErr(err)
	diff.TestString(t, normalize(data), normalize([]byte(expect)))
}

const (
	twoBlogs     = `insert into blogs (name) values ('a'); insert into blogs (name) values ('b');`
	twoBlogURLs  = `insert into blogs (name, url) values ('a', 'http://a.com'); insert into blogs (name, url) values ('b', 'http://b.com');`
	abcBadBlogs  = `insert into blogs (name) values ('abc'); insert into blogs (name) values ('bad');`
	twoPosts     = twoBlogs + `insert into posts (blog_id, title, slug) values (1, 'b', 's'); insert into posts (blog_id, title, slug) values (2, 'b', 's');`
	oneVariable  = `insert into variables (name, key, value, email, count) values ('a', 'b', 'c', 'd', 0);`
	postColumns  = `"id", "blog_id", "title", "slug", "created_at"`
	blogsColumns = `"id", "name", "url", "active"`
)

func TestV1BlogsCreate(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()

	db := seed(t, "")
	blogRow, err := blog.Create(ctx, db, blog.New().Name("a"))
	is.NoErr(err)
	is.Equal(blogRow.ID, 1)

	db = seed(t, "")
	blogs, err := blog.CreateMany(ctx, db, blog.New().Name("a"), blog.New().Name("b"))
	is.NoErr(err)
	equalJSON(t, blogs, `[{"id":1,"name":"a"},{"id":2,"name":"b"}]`)

	// v1 returned the rowid of tables without a primary key
	db = seed(t, "")
	migrateRow, err := migrate.Create(ctx, db, migrate.New().Version(0))
	is.NoErr(err)
	equalJSON(t, migrateRow, `{}`)

	// shadow tables of a virtual table are skipped
	db = seed(t, "")
	documentRow, err := document.Create(ctx, db, document.New().Title("A"))
	is.NoErr(err)
	equalJSON(t, documentRow, `{"id":1,"slug":"a","title":"A"}`)
}

func TestV1BlogsFind(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()

	db := seed(t, twoBlogs)
	row, err := blog.Find(ctx, db)
	is.NoErr(err)
	equalJSON(t, row, `{"id":1,"name":"a"}`)

	db = seed(t, "")
	_, err = blog.Find(ctx, db)
	is.True(pogo.IsNotFound(err))
	is.Equal(err.Error(), "pogo: blog not found")

	db = seed(t, twoBlogs)
	row, err = blog.Find(ctx, db, blog.Where().Name("b"))
	is.NoErr(err)
	equalJSON(t, row, `{"id":2,"name":"b"}`)

	// v1's FindByRowID
	db = seed(t, twoBlogs)
	row, err = blog.FindByID(ctx, db, 2)
	is.NoErr(err)
	equalJSON(t, row, `{"id":2,"name":"b"}`)

	db = seed(t, twoBlogURLs)
	row, err = blog.FindByURL(ctx, db, "http://b.com")
	is.NoErr(err)
	equalJSON(t, row, `{"id":2,"name":"b","url":"http://b.com"}`)

	db = seed(t, twoBlogs)
	blogs, err := blog.FindMany(ctx, db)
	is.NoErr(err)
	equalJSON(t, blogs, `[{"id":1,"name":"a"},{"id":2,"name":"b"}]`)

	db = seed(t, twoBlogs)
	blogs, err = blog.FindMany(ctx, db, blog.Where().Name("a"))
	is.NoErr(err)
	equalJSON(t, blogs, `[{"id":1,"name":"a"}]`)
	is.Equal(db.queries, []string{`SELECT ` + blogsColumns + ` FROM "blogs" WHERE "name" = ?1`})
}

func TestV1PostsFind(t *testing.T) {
	is := is.New(t)
	db := seed(t, twoPosts)
	row, err := post.FindByBlogIDAndSlug(t.Context(), db, 2, "s")
	is.NoErr(err)
	is.True(row.CreatedAt != nil)
	row.CreatedAt = nil
	equalJSON(t, row, `{"blog_id":2,"id":2,"slug":"s","title":"b"}`)
	is.Equal(db.queries, []string{`SELECT ` + postColumns + ` FROM "posts" WHERE "blog_id" = ?1 AND "slug" = ?2`})
}

func TestV1BlogsUpdate(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()

	// v1's Update without a filter is UpdateAll
	db := seed(t, twoBlogs)
	blogs, err := blog.UpdateAll(ctx, db, blog.New().Name("c"))
	is.NoErr(err)
	is.Equal(len(blogs), 2)

	// v1's Update with a filter is UpdateMany
	db = seed(t, twoBlogs)
	blogs, err = blog.UpdateMany(ctx, db, blog.New().Name("c"), blog.Where().Name("b"))
	is.NoErr(err)
	equalJSON(t, blogs, `[{"id":2,"name":"c"}]`)

	// UpdateMany doesn't fail when nothing matches, but UpdateBy does
	db = seed(t, twoBlogs)
	blogs, err = blog.UpdateMany(ctx, db, blog.New().Name("c"), blog.Where().Name("c"))
	is.NoErr(err)
	is.Equal(len(blogs), 0)

	db = seed(t, twoBlogs)
	row, err := blog.UpdateByID(ctx, db, 1, blog.New().Name("c"))
	is.NoErr(err)
	equalJSON(t, row, `{"id":1,"name":"c"}`)

	db = seed(t, twoBlogs)
	_, err = blog.UpdateByID(ctx, db, 3, blog.New().Name("c"))
	is.True(pogo.IsNotFound(err))
	is.Equal(err.Error(), "pogo: blog not found")

	db = seed(t, twoBlogURLs)
	row, err = blog.UpdateByURL(ctx, db, "http://b.com", blog.New().Name("c"))
	is.NoErr(err)
	equalJSON(t, row, `{"id":2,"name":"c","url":"http://b.com"}`)

	db = seed(t, twoBlogURLs)
	_, err = blog.UpdateByURL(ctx, db, "http://c.com", blog.New().Name("c"))
	is.True(pogo.IsNotFound(err))
}

func TestV1PostsUpdate(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()

	db := seed(t, twoPosts)
	row, err := post.UpdateByBlogIDAndSlug(ctx, db, 2, "s", post.New().Title("c"))
	is.NoErr(err)
	is.Equal(row.Title, "c")

	db = seed(t, twoPosts)
	_, err = post.UpdateByBlogIDAndSlug(ctx, db, 2, "z", post.New().Title("c"))
	is.True(pogo.IsNotFound(err))
	is.Equal(err.Error(), "pogo: post not found")
}

func TestV1BlogsDelete(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()

	// v1's Delete without a filter is DeleteAll
	db := seed(t, twoBlogURLs)
	blogs, err := blog.DeleteAll(ctx, db)
	is.NoErr(err)
	is.Equal(len(blogs), 2)

	// v1's Delete with a filter is DeleteMany
	db = seed(t, twoBlogURLs)
	blogs, err = blog.DeleteMany(ctx, db, blog.Where().URL("http://b.com"))
	is.NoErr(err)
	equalJSON(t, blogs, `[{"id":2,"name":"b","url":"http://b.com"}]`)

	// DeleteAll doesn't fail when there's nothing to delete
	db = seed(t, "")
	blogs, err = blog.DeleteAll(ctx, db)
	is.NoErr(err)
	is.Equal(len(blogs), 0)

	db = seed(t, twoBlogURLs)
	row, err := blog.DeleteByID(ctx, db, 1)
	is.NoErr(err)
	is.Equal(row.Name, "a")

	db = seed(t, twoBlogURLs)
	_, err = blog.DeleteByID(ctx, db, 10)
	is.True(pogo.IsNotFound(err))
	is.Equal(err.Error(), "pogo: blog not found")

	db = seed(t, twoBlogURLs)
	row, err = blog.DeleteByURL(ctx, db, "http://b.com")
	is.NoErr(err)
	is.Equal(row.Name, "b")

	db = seed(t, twoBlogURLs)
	_, err = blog.DeleteByURL(ctx, db, "http://c.com")
	is.True(pogo.IsNotFound(err))
}

func TestV1BlogsUpsert(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()

	// v1's Upsert by the primary key is UpsertByID
	db := seed(t, twoBlogs)
	row, err := blog.UpsertByID(ctx, db, blog.New().ID(1).Name("c"))
	is.NoErr(err)
	equalJSON(t, row, `{"id":1,"name":"c"}`)

	db = seed(t, twoBlogs)
	row, err = blog.UpsertByID(ctx, db, blog.New().ID(2).Name("c"))
	is.NoErr(err)
	equalJSON(t, row, `{"id":2,"name":"c"}`)
	blogs, err := blog.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(blogs), 2)

	// creates
	db = seed(t, twoBlogURLs)
	row, err = blog.UpsertByURL(ctx, db, blog.New().URL("http://c.com").Name("c"))
	is.NoErr(err)
	equalJSON(t, row, `{"id":3,"name":"c","url":"http://c.com"}`)

	// updates
	db = seed(t, twoBlogURLs)
	row, err = blog.UpsertByURL(ctx, db, blog.New().URL("http://b.com").Name("c"))
	is.NoErr(err)
	equalJSON(t, row, `{"id":2,"name":"c","url":"http://b.com"}`)
}

func TestV1Variables(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	const expect = `{"email":"d","key":"b","name":"a","value":"c"}`

	db := seed(t, oneVariable)
	variableRow, err := variable.FindByNameAndKey(ctx, db, "a", "b")
	is.NoErr(err)
	equalJSON(t, variableRow, expect)

	db = seed(t, oneVariable)
	variableRow, err = variable.FindByValueAndEmail(ctx, db, "c", "d")
	is.NoErr(err)
	equalJSON(t, variableRow, expect)

	db = seed(t, oneVariable)
	variableRow, err = variable.UpdateByNameAndKey(ctx, db, "a", "b", variable.New().Email("e"))
	is.NoErr(err)
	is.Equal(variableRow.Email, "e")

	db = seed(t, oneVariable)
	variableRow, err = variable.UpdateByValueAndEmail(ctx, db, "c", "d", variable.New().Count(1))
	is.NoErr(err)
	is.Equal(variableRow.Count, 1)

	db = seed(t, oneVariable)
	_, err = variable.DeleteByNameAndKey(ctx, db, "a", "b")
	is.NoErr(err)

	db = seed(t, oneVariable)
	_, err = variable.DeleteByValueAndEmail(ctx, db, "c", "d")
	is.NoErr(err)
	variables, err := variable.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(variables), 0)

	db = seed(t, "")
	variableRow, err = variable.UpsertByNameAndKey(ctx, db, variable.New().Key("a").Name("b").Value("c").Email("d").Count(0))
	is.NoErr(err)
	equalJSON(t, variableRow, `{"email":"d","key":"a","name":"b","value":"c"}`)

	// updates the row with the same value and email, including its primary key
	db = seed(t, oneVariable)
	variableRow, err = variable.UpsertByValueAndEmail(ctx, db, variable.New().Value("c").Email("d").Name("h").Key("g").Count(1))
	is.NoErr(err)
	equalJSON(t, variableRow, `{"count":1,"email":"d","key":"g","name":"h","value":"c"}`)
	variables, err = variable.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(variables), 1)

	// creates
	db = seed(t, oneVariable)
	_, err = variable.UpsertByValueAndEmail(ctx, db, variable.New().Value("c").Email("r").Name("h").Key("g").Count(1))
	is.NoErr(err)
	variables, err = variable.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(variables), 2)
}

func TestV1BlogsWhere(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := seed(t, abcBadBlogs+`update blogs set active = true where name = 'abc';`)
	find := func(filter *blog.Filter) string {
		t.Helper()
		row, err := blog.Find(ctx, db, filter)
		is.NoErr(err)
		return row.Name
	}
	is.Equal(find(blog.Where().NameNot("abc")), "bad")
	is.Equal(find(blog.Where().NameContains("d")), "bad")
	is.Equal(find(blog.Where().NameNotContains("d")), "abc")
	is.Equal(find(blog.Where().NameStartsWith("ab")), "abc")
	is.Equal(find(blog.Where().NameNotStartsWith("ba")), "abc")
	is.Equal(find(blog.Where().NameEndsWith("bc")), "abc")
	is.Equal(find(blog.Where().NameNotEndsWith("ad")), "abc")
	is.Equal(find(blog.Where().NameLt("abd")), "abc")
	is.Equal(find(blog.Where().NameLte("abc")), "abc")
	is.Equal(find(blog.Where().NameGt("abd")), "bad")
	is.Equal(find(blog.Where().NameGte("bad")), "bad")
	is.Equal(find(blog.Where().ID(1)), "abc")
	is.Equal(find(blog.Where().IDNot(2)), "abc")
	is.Equal(find(blog.Where().IDLt(2)), "abc")
	is.Equal(find(blog.Where().IDLte(1)), "abc")
	is.Equal(find(blog.Where().IDGt(1)), "bad")
	is.Equal(find(blog.Where().IDGte(2)), "bad")
	// booleans, and combining them, which v1 didn't support
	is.Equal(find(blog.Where().Active(true)), "abc")
	is.Equal(find(blog.Where().Active(false).Name("bad")), "bad")
	row, err := blog.Find(ctx, db, blog.Where().Active(true))
	is.NoErr(err)
	equalJSON(t, row, `{"active":true,"id":1,"name":"abc"}`)
}

// v1 had TODOs for filtering floats and datetimes
func TestV1FloatsAndDatetimes(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := seed(t, `
		insert into rankings (harmonic_rank, harmonic_value, crawled_at) values (1, 1.03, '2026-01-01 00:00:00');
		insert into rankings (harmonic_rank, harmonic_value, crawled_at) values (2, 2.05, '2026-02-01 00:00:00');
	`)
	row, err := ranking.Find(ctx, db, ranking.Where().HarmonicValue(1.03))
	is.NoErr(err)
	is.Equal(row.HarmonicRank, int64(1))
	row, err = ranking.Find(ctx, db, ranking.Where().CrawledAtGte(row.CrawledAt.AddDate(0, 0, 1)))
	is.NoErr(err)
	is.Equal(row.HarmonicRank, int64(2))
}
