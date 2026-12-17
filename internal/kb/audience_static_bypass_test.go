package kb_test

import (
	"strings"
	"testing"
)

const fxHead = "package x\nimport \"github.com/manish96170/draqen-api/internal/kb/visibility\"\nvar _ = visibility.Anonymous\n"

type fixture struct {
	name, rel, body string
	bad             bool
}

func runFixtures(t *testing.T, tests []fixture) {
	t.Helper()
	for _, tc := range tests {
		src := fxHead + tc.body
		if strings.HasPrefix(tc.body, "package ") {
			src = tc.body
		}
		if got := violations(tc.rel, src); (len(got) > 0) != tc.bad {
			t.Errorf("%s: violations=%v, want bad=%v", tc.name, got, tc.bad)
		}
	}
}

const qa = "`SELECT id FROM kb_articles a WHERE ` + w"

func TestRule18Passing(t *testing.T) {
	runFixtures(t, []fixture{
		{"Apply on same statement builder", "read/a.go", "func f(b any) { w := visibility.Apply(b, visibility.Viewer{}, \"a\"); _ = " + qa + " }", false},
		{"Article fragment", "read/a.go", "func f() { fr := visibility.Article(visibility.Viewer{}, \"a\"); _ = `SELECT 1 FROM kb_articles a WHERE ` + fmtx(fr) }", false},
		{"category query with Category", "read/a.go", "func f() { c := visibility.Category(visibility.Viewer{}, \"c\"); _ = `SELECT 1 FROM kb_categories c` + c }", false},
		{"both tables both predicates", "read/a.go", "func f(b any) { w := visibility.Apply(b, visibility.Viewer{}, \"a\"); c := visibility.ApplyCategory(b, visibility.Viewer{}, \"c\"); _ = `SELECT 1 FROM kb_articles a JOIN kb_categories c ON 1=1 WHERE ` + w + c }", false},
		{"aliased import", "read/a.go", "package x\nimport v \"github.com/manish96170/draqen-api/internal/kb/visibility\"\nfunc f(b any) { w := v.Apply(b, v.Viewer{}, \"a\"); _ = " + qa + " }", false},
		{"marker above statement", "article/a.go", "func f() {\n// kb:authoring-query\n_ = " + qa + " }", false},
		{"writes are not reads", "article/a.go", "func f() { _ = `INSERT INTO kb_articles (id) VALUES (1)`; _ = `UPDATE kb_articles SET x=1`; _ = `DELETE FROM kb_articles` }", false},
		{"unrelated table", "read/a.go", "func f() { _ = `SELECT 1 FROM kb_feedback` }", false},
		{"column name is not a table", "read/a.go", "func f() { _ = `SELECT from_kb_articles` }", false},
		{"predicate package exempt", "visibility/a.go", "func f() { _ = " + qa + " }", false},
		{"test files exempt", "read/a_test.go", "func f() { _ = " + qa + " }", false},
	})
}

func TestRule18Bypasses(t *testing.T) {
	runFixtures(t, []fixture{
		{"no predicate", "read/a.go", "func f() { _ = `SELECT 1 FROM kb_articles` }", true},
		{"predicate only in a comment", "read/a.go", "func f() {\n// visibility.Apply(b, v, \"a\")\n_ = `SELECT 1 FROM kb_articles` }", true},
		{"predicate in a string", "read/a.go", "func f() { _ = \"visibility.Apply(\"; _ = `SELECT 1 FROM kb_articles` }", true},
		{"(a) second unfiltered query in the same function", "read/a.go", "func f(b any) { w := visibility.Apply(b, visibility.Viewer{}, \"a\"); _ = " + qa + "; _ = `SELECT 1 FROM kb_articles` }", true},
		{"(a) second query on categories", "read/a.go", "func f(b any) { w := visibility.Apply(b, visibility.Viewer{}, \"a\"); _ = " + qa + "; _ = `SELECT 1 FROM kb_categories` }", true},
		{"predicate in another function", "read/a.go", "func f() { _ = `SELECT 1 FROM kb_articles` }\nfunc g() { visibility.Apply(nil, visibility.Viewer{}, \"a\") }", true},
		{"category predicate does not cover articles", "read/a.go", "func f() { c := visibility.ApplyCategory(nil, visibility.Viewer{}, \"c\"); _ = `SELECT 1 FROM kb_articles` + c }", true},
		{"(b) closure predicate does not vouch for the outer query", "read/a.go", "func f() { _ = `SELECT 1 FROM kb_articles`; _ = func() { visibility.Apply(nil, visibility.Viewer{}, \"a\") } }", true},
		{"(b) outer predicate does not vouch for a closure query", "read/a.go", "func f(b any) { w := visibility.Apply(b, visibility.Viewer{}, \"a\"); _ = w; _ = func() { _ = `SELECT 1 FROM kb_articles` } }", true},
		{"(c) schema qualified", "read/a.go", "func f() { _ = `SELECT 1 FROM public.kb_articles` }", true},
		{"(c) quoted schema and table", "read/a.go", "func f() { _ = `SELECT 1 FROM \"public\".\"kb_categories\"` }", true},
		{"(c) join", "http/a.go", "func f() { _ = `x JOIN public.kb_articles a ON 1=1` }", true},
		{"(c) lower case", "http/a.go", "func f() { _ = `select 1 from kb_articles` }", true},
		{"(d) concatenated literals", "read/a.go", "func f() { _ = \"SELECT 1 FR\" + \"OM kb_\" + \"articles\" }", true},
		{"(d) split before the table", "read/a.go", "func f() { _ = \"SELECT 1 FROM \" + \"kb_articles a\" }", true},
		{"(d) Sprintf with constant table", "read/a.go", "func f() { _ = fmt.Sprintf(\"SELECT 1 FROM %s a\", \"kb_articles\") }", true},
		{"(d) const reference", "read/a.go", "const base = \"SELECT 1 FROM \"\nconst tbl = \"kb_articles\"\nfunc f() { _ = base + tbl }", true},
		{"(d) strings.Join of literals", "read/a.go", "func f() { _ = strings.Join([]string{\"SELECT 1\", \"FROM kb_articles\"}, \" \") }", true},
		{"package level query used in a function", "http/a.go", "const qq = `SELECT 1 FROM kb_articles`\nfunc f() { _ = qq }", true},
		{"dynamic table name", "read/a.go", "func f(tbl string) { _ = \"SELECT 1 FROM \" + tbl }", true},
		{"dynamic table in Sprintf", "read/a.go", "func f(tbl string) { _ = fmt.Sprintf(\"SELECT 1 FROM %s\", tbl) }", true},
		{"marker in a reader dir read", "read/a.go", "func f() {\n// kb:authoring-query\n_ = `SELECT 1 FROM kb_articles` }", true},
		{"marker in a reader dir public", "public/a.go", "func f() {\n// kb:authoring-query\n_ = `SELECT 1 FROM kb_articles` }", true},
		{"marker in another function", "article/a.go", "func g() {\n// kb:authoring-query\n_ = 1 }\nfunc f() { _ = `SELECT 1 FROM kb_articles` }", true},
		{"marker on another statement", "article/a.go", "func f() {\n// kb:authoring-query\n_ = 1\n_ = `SELECT 1 FROM kb_articles` }", true},
		{"marker not directly above", "article/a.go", "func f() {\n// kb:authoring-query\n\n_ = `SELECT 1 FROM kb_articles` }", true},
		{"marker covers only its statement", "article/a.go", "func f() {\n// kb:authoring-query\n_ = `SELECT 1 FROM kb_articles`\n_ = `SELECT 2 FROM kb_articles` }", true},
		{"other package named visibility", "read/a.go", "package x\nimport \"other/visibility\"\nfunc f() { _ = `SELECT 1 FROM kb_articles`; visibility.Apply() }", true},
	})
}
