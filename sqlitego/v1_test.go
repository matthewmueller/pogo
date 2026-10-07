package sqlitego_test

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
	"github.com/matthewmueller/pogo/sqlitego/internal/pogo"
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
	blog, err := pogo.Blogs.Create(ctx, db, pogo.Blogs.New().Name("a"))
	is.NoErr(err)
	is.Equal(blog.ID, 1)

	db = seed(t, "")
	blogs, err := pogo.Blogs.CreateMany(ctx, db, pogo.Blogs.New().Name("a"), pogo.Blogs.New().Name("b"))
	is.NoErr(err)
	equalJSON(t, blogs, `[{"id":1,"name":"a"},{"id":2,"name":"b"}]`)

	// v1 returned the rowid of tables without a primary key
	db = seed(t, "")
	migrate, err := pogo.Migrates.Create(ctx, db, pogo.Migrates.New().Version(0))
	is.NoErr(err)
	equalJSON(t, migrate, `{}`)

	// shadow tables of a virtual table are skipped
	db = seed(t, "")
	document, err := pogo.Documents.Create(ctx, db, pogo.Documents.New().Title("A"))
	is.NoErr(err)
	equalJSON(t, document, `{"id":1,"slug":"a","title":"A"}`)
}

func TestV1BlogsFind(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()

	db := seed(t, twoBlogs)
	blog, err := pogo.Blogs.Find(ctx, db)
	is.NoErr(err)
	equalJSON(t, blog, `{"id":1,"name":"a"}`)

	db = seed(t, "")
	_, err = pogo.Blogs.Find(ctx, db)
	is.True(pogo.IsNotFound(err))
	is.Equal(err.Error(), "pogo: blog not found")

	db = seed(t, twoBlogs)
	blog, err = pogo.Blogs.Find(ctx, db, pogo.Blogs.Where().Name("b"))
	is.NoErr(err)
	equalJSON(t, blog, `{"id":2,"name":"b"}`)

	// v1's FindByRowID
	db = seed(t, twoBlogs)
	blog, err = pogo.Blogs.FindByID(ctx, db, 2)
	is.NoErr(err)
	equalJSON(t, blog, `{"id":2,"name":"b"}`)

	db = seed(t, twoBlogURLs)
	blog, err = pogo.Blogs.FindByURL(ctx, db, "http://b.com")
	is.NoErr(err)
	equalJSON(t, blog, `{"id":2,"name":"b","url":"http://b.com"}`)

	db = seed(t, twoBlogs)
	blogs, err := pogo.Blogs.FindMany(ctx, db)
	is.NoErr(err)
	equalJSON(t, blogs, `[{"id":1,"name":"a"},{"id":2,"name":"b"}]`)

	db = seed(t, twoBlogs)
	blogs, err = pogo.Blogs.FindMany(ctx, db, pogo.Blogs.Where().Name("a"))
	is.NoErr(err)
	equalJSON(t, blogs, `[{"id":1,"name":"a"}]`)
	is.Equal(db.queries, []string{`SELECT ` + blogsColumns + ` FROM "blogs" WHERE "name" = ?1`})
}

func TestV1PostsFind(t *testing.T) {
	is := is.New(t)
	db := seed(t, twoPosts)
	post, err := pogo.Posts.FindByBlogIDAndSlug(t.Context(), db, 2, "s")
	is.NoErr(err)
	is.True(post.CreatedAt != nil)
	post.CreatedAt = nil
	equalJSON(t, post, `{"blog_id":2,"id":2,"slug":"s","title":"b"}`)
	is.Equal(db.queries, []string{`SELECT ` + postColumns + ` FROM "posts" WHERE "blog_id" = ?1 AND "slug" = ?2`})
}

func TestV1BlogsUpdate(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()

	// v1's Update without a filter is UpdateAll
	db := seed(t, twoBlogs)
	blogs, err := pogo.Blogs.UpdateAll(ctx, db, pogo.Blogs.New().Name("c"))
	is.NoErr(err)
	is.Equal(len(blogs), 2)

	// v1's Update with a filter is UpdateMany
	db = seed(t, twoBlogs)
	blogs, err = pogo.Blogs.UpdateMany(ctx, db, pogo.Blogs.New().Name("c"), pogo.Blogs.Where().Name("b"))
	is.NoErr(err)
	equalJSON(t, blogs, `[{"id":2,"name":"c"}]`)

	// UpdateMany doesn't fail when nothing matches, but UpdateBy does
	db = seed(t, twoBlogs)
	blogs, err = pogo.Blogs.UpdateMany(ctx, db, pogo.Blogs.New().Name("c"), pogo.Blogs.Where().Name("c"))
	is.NoErr(err)
	is.Equal(len(blogs), 0)

	db = seed(t, twoBlogs)
	blog, err := pogo.Blogs.UpdateByID(ctx, db, 1, pogo.Blogs.New().Name("c"))
	is.NoErr(err)
	equalJSON(t, blog, `{"id":1,"name":"c"}`)

	db = seed(t, twoBlogs)
	_, err = pogo.Blogs.UpdateByID(ctx, db, 3, pogo.Blogs.New().Name("c"))
	is.True(pogo.IsNotFound(err))
	is.Equal(err.Error(), "pogo: blog not found")

	db = seed(t, twoBlogURLs)
	blog, err = pogo.Blogs.UpdateByURL(ctx, db, "http://b.com", pogo.Blogs.New().Name("c"))
	is.NoErr(err)
	equalJSON(t, blog, `{"id":2,"name":"c","url":"http://b.com"}`)

	db = seed(t, twoBlogURLs)
	_, err = pogo.Blogs.UpdateByURL(ctx, db, "http://c.com", pogo.Blogs.New().Name("c"))
	is.True(pogo.IsNotFound(err))
}

func TestV1PostsUpdate(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()

	db := seed(t, twoPosts)
	post, err := pogo.Posts.UpdateByBlogIDAndSlug(ctx, db, 2, "s", pogo.Posts.New().Title("c"))
	is.NoErr(err)
	is.Equal(post.Title, "c")

	db = seed(t, twoPosts)
	_, err = pogo.Posts.UpdateByBlogIDAndSlug(ctx, db, 2, "z", pogo.Posts.New().Title("c"))
	is.True(pogo.IsNotFound(err))
	is.Equal(err.Error(), "pogo: post not found")
}

func TestV1BlogsDelete(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()

	// v1's Delete without a filter is DeleteAll
	db := seed(t, twoBlogURLs)
	blogs, err := pogo.Blogs.DeleteAll(ctx, db)
	is.NoErr(err)
	is.Equal(len(blogs), 2)

	// v1's Delete with a filter is DeleteMany
	db = seed(t, twoBlogURLs)
	blogs, err = pogo.Blogs.DeleteMany(ctx, db, pogo.Blogs.Where().URL("http://b.com"))
	is.NoErr(err)
	equalJSON(t, blogs, `[{"id":2,"name":"b","url":"http://b.com"}]`)

	// DeleteAll doesn't fail when there's nothing to delete
	db = seed(t, "")
	blogs, err = pogo.Blogs.DeleteAll(ctx, db)
	is.NoErr(err)
	is.Equal(len(blogs), 0)

	db = seed(t, twoBlogURLs)
	blog, err := pogo.Blogs.DeleteByID(ctx, db, 1)
	is.NoErr(err)
	is.Equal(blog.Name, "a")

	db = seed(t, twoBlogURLs)
	_, err = pogo.Blogs.DeleteByID(ctx, db, 10)
	is.True(pogo.IsNotFound(err))
	is.Equal(err.Error(), "pogo: blog not found")

	db = seed(t, twoBlogURLs)
	blog, err = pogo.Blogs.DeleteByURL(ctx, db, "http://b.com")
	is.NoErr(err)
	is.Equal(blog.Name, "b")

	db = seed(t, twoBlogURLs)
	_, err = pogo.Blogs.DeleteByURL(ctx, db, "http://c.com")
	is.True(pogo.IsNotFound(err))
}

func TestV1BlogsUpsert(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()

	// v1's Upsert by the primary key is UpsertByID
	db := seed(t, twoBlogs)
	blog, err := pogo.Blogs.UpsertByID(ctx, db, pogo.Blogs.New().ID(1).Name("c"))
	is.NoErr(err)
	equalJSON(t, blog, `{"id":1,"name":"c"}`)

	db = seed(t, twoBlogs)
	blog, err = pogo.Blogs.UpsertByID(ctx, db, pogo.Blogs.New().ID(2).Name("c"))
	is.NoErr(err)
	equalJSON(t, blog, `{"id":2,"name":"c"}`)
	blogs, err := pogo.Blogs.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(blogs), 2)

	// creates
	db = seed(t, twoBlogURLs)
	blog, err = pogo.Blogs.UpsertByURL(ctx, db, pogo.Blogs.New().URL("http://c.com").Name("c"))
	is.NoErr(err)
	equalJSON(t, blog, `{"id":3,"name":"c","url":"http://c.com"}`)

	// updates
	db = seed(t, twoBlogURLs)
	blog, err = pogo.Blogs.UpsertByURL(ctx, db, pogo.Blogs.New().URL("http://b.com").Name("c"))
	is.NoErr(err)
	equalJSON(t, blog, `{"id":2,"name":"c","url":"http://b.com"}`)
}

func TestV1Variables(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	const expect = `{"email":"d","key":"b","name":"a","value":"c"}`

	db := seed(t, oneVariable)
	variable, err := pogo.Variables.FindByNameAndKey(ctx, db, "a", "b")
	is.NoErr(err)
	equalJSON(t, variable, expect)

	db = seed(t, oneVariable)
	variable, err = pogo.Variables.FindByValueAndEmail(ctx, db, "c", "d")
	is.NoErr(err)
	equalJSON(t, variable, expect)

	db = seed(t, oneVariable)
	variable, err = pogo.Variables.UpdateByNameAndKey(ctx, db, "a", "b", pogo.Variables.New().Email("e"))
	is.NoErr(err)
	is.Equal(variable.Email, "e")

	db = seed(t, oneVariable)
	variable, err = pogo.Variables.UpdateByValueAndEmail(ctx, db, "c", "d", pogo.Variables.New().Count(1))
	is.NoErr(err)
	is.Equal(variable.Count, 1)

	db = seed(t, oneVariable)
	_, err = pogo.Variables.DeleteByNameAndKey(ctx, db, "a", "b")
	is.NoErr(err)

	db = seed(t, oneVariable)
	_, err = pogo.Variables.DeleteByValueAndEmail(ctx, db, "c", "d")
	is.NoErr(err)
	variables, err := pogo.Variables.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(variables), 0)

	db = seed(t, "")
	variable, err = pogo.Variables.UpsertByNameAndKey(ctx, db, pogo.Variables.New().Key("a").Name("b").Value("c").Email("d").Count(0))
	is.NoErr(err)
	equalJSON(t, variable, `{"email":"d","key":"a","name":"b","value":"c"}`)

	// updates the row with the same value and email, including its primary key
	db = seed(t, oneVariable)
	variable, err = pogo.Variables.UpsertByValueAndEmail(ctx, db, pogo.Variables.New().Value("c").Email("d").Name("h").Key("g").Count(1))
	is.NoErr(err)
	equalJSON(t, variable, `{"count":1,"email":"d","key":"g","name":"h","value":"c"}`)
	variables, err = pogo.Variables.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(variables), 1)

	// creates
	db = seed(t, oneVariable)
	_, err = pogo.Variables.UpsertByValueAndEmail(ctx, db, pogo.Variables.New().Value("c").Email("r").Name("h").Key("g").Count(1))
	is.NoErr(err)
	variables, err = pogo.Variables.FindMany(ctx, db)
	is.NoErr(err)
	is.Equal(len(variables), 2)
}

func TestV1BlogsWhere(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := seed(t, abcBadBlogs+`update blogs set active = true where name = 'abc';`)
	find := func(where *pogo.BlogsWhere) string {
		t.Helper()
		blog, err := pogo.Blogs.Find(ctx, db, where)
		is.NoErr(err)
		return blog.Name
	}
	where := pogo.Blogs.Where
	is.Equal(find(where().NameNot("abc")), "bad")
	is.Equal(find(where().NameContains("d")), "bad")
	is.Equal(find(where().NameNotContains("d")), "abc")
	is.Equal(find(where().NameStartsWith("ab")), "abc")
	is.Equal(find(where().NameNotStartsWith("ba")), "abc")
	is.Equal(find(where().NameEndsWith("bc")), "abc")
	is.Equal(find(where().NameNotEndsWith("ad")), "abc")
	is.Equal(find(where().NameLt("abd")), "abc")
	is.Equal(find(where().NameLte("abc")), "abc")
	is.Equal(find(where().NameGt("abd")), "bad")
	is.Equal(find(where().NameGte("bad")), "bad")
	is.Equal(find(where().ID(1)), "abc")
	is.Equal(find(where().IDNot(2)), "abc")
	is.Equal(find(where().IDLt(2)), "abc")
	is.Equal(find(where().IDLte(1)), "abc")
	is.Equal(find(where().IDGt(1)), "bad")
	is.Equal(find(where().IDGte(2)), "bad")
	// booleans, and combining them, which v1 didn't support
	is.Equal(find(where().Active(true)), "abc")
	is.Equal(find(where().Active(false).Name("bad")), "bad")
	blog, err := pogo.Blogs.Find(ctx, db, where().Active(true))
	is.NoErr(err)
	equalJSON(t, blog, `{"active":true,"id":1,"name":"abc"}`)
}

// v1 had TODOs for filtering floats and datetimes
func TestV1FloatsAndDatetimes(t *testing.T) {
	is := is.New(t)
	ctx := t.Context()
	db := seed(t, `
		insert into rankings (harmonic_rank, harmonic_value, crawled_at) values (1, 1.03, '2026-01-01 00:00:00');
		insert into rankings (harmonic_rank, harmonic_value, crawled_at) values (2, 2.05, '2026-02-01 00:00:00');
	`)
	ranking, err := pogo.Rankings.Find(ctx, db, pogo.Rankings.Where().HarmonicValue(1.03))
	is.NoErr(err)
	is.Equal(ranking.HarmonicRank, int64(1))
	ranking, err = pogo.Rankings.Find(ctx, db, pogo.Rankings.Where().CrawledAtGte(ranking.CrawledAt.AddDate(0, 0, 1)))
	is.NoErr(err)
	is.Equal(ranking.HarmonicRank, int64(2))
}
