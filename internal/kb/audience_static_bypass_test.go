package kb_test

import "testing"

const fxHead = "package x\nimport \"github.com/manish96170/draqen-api/internal/kb/visibility\"\nvar _ = visibility.Anonymous\n"

func TestRule18DetectorBypasses(t *testing.T) {
	const q = "`SELECT id FROM kb_articles a WHERE true`"
	tests := []struct {
		name, rel, src string
		bad            bool
	}{
		{"through Apply", "read/a.go", fxHead + "func f() { _ = " + q + "; visibility.Apply(nil, visibility.Viewer{}, \"a\") }", false},
		{"through Article", "read/a.go", fxHead + "func f() { _ = " + q + "; _ = visibility.Article(visibility.Viewer{}, \"a\") }", false},
		{"no predicate", "read/a.go", fxHead + "func f() { _ = " + q + " }", true},
		{"predicate only in a comment", "read/a.go", fxHead + "func f() {\n// visibility.Apply(b, v, \"a\")\n_ = " + q + " }", true},
		{"predicate in a string", "read/a.go", fxHead + "func f() { _ = \"visibility.Apply(\"; _ = " + q + " }", true},
		{"predicate in another function", "read/a.go", fxHead + "func f() { _ = " + q + " }\nfunc g() { visibility.Apply(nil, visibility.Viewer{}, \"a\") }", true},
		{"category predicate does not cover articles", "read/a.go", fxHead + "func f() { _ = " + q + "; visibility.ApplyCategory(nil, visibility.Viewer{}, \"c\") }", true},
		{"article predicate does not cover categories", "read/a.go", fxHead + "func f() { _ = `SELECT 1 FROM kb_categories c`; visibility.Apply(nil, visibility.Viewer{}, \"a\") }", true},
		{"category query with Category", "read/a.go", fxHead + "func f() { _ = `SELECT 1 FROM kb_categories c`; _ = visibility.Category(visibility.Viewer{}, \"c\") }", false},
		{"join is a read", "http/a.go", fxHead + "func f() { _ = `x JOIN kb_articles a ON 1=1` }", true},
		{"lower case", "http/a.go", fxHead + "func f() { _ = `select 1 from kb_articles` }", true},
		{"package level query", "http/a.go", fxHead + "const qq = " + q, true},
		{"marker above statement", "article/a.go", fxHead + "func f() {\n// kb:authoring-query\n_ = " + q + " }", false},
		{"marker in a reader dir read", "read/a.go", fxHead + "func f() {\n// kb:authoring-query\n_ = " + q + " }", true},
		{"marker in a reader dir public", "public/a.go", fxHead + "func f() {\n// kb:authoring-query\n_ = " + q + " }", true},
		{"marker in another function", "article/a.go", fxHead + "func g() {\n// kb:authoring-query\n_ = 1 }\nfunc f() { _ = " + q + " }", true},
		{"marker on another statement", "article/a.go", fxHead + "func f() {\n// kb:authoring-query\n_ = 1\n_ = " + q + " }", true},
		{"marker not directly above", "article/a.go", fxHead + "func f() {\n// kb:authoring-query\n\n_ = " + q + " }", true},
		{"predicate package exempt", "visibility/a.go", fxHead + "func f() { _ = " + q + " }", false},
		{"test files exempt", "read/a_test.go", fxHead + "func f() { _ = " + q + " }", false},
		{"unrelated table", "read/a.go", fxHead + "func f() { _ = `SELECT 1 FROM kb_feedback` }", false},
		{"column name is not a table", "read/a.go", fxHead + "func f() { _ = `SELECT from_kb_articles` }", false},
		{"aliased import", "read/a.go", "package x\nimport v \"github.com/manish96170/draqen-api/internal/kb/visibility\"\nfunc f() { _ = " + q + "; v.Apply(nil, v.Viewer{}, \"a\") }", false},
		{"other package named visibility", "read/a.go", "package x\nimport \"other/visibility\"\nfunc f() { _ = " + q + "; visibility.Apply() }", true},
	}
	for _, tc := range tests {
		got := violations(tc.rel, tc.src)
		if (len(got) > 0) != tc.bad {
			t.Errorf("%s: violations=%v, want bad=%v", tc.name, got, tc.bad)
		}
	}
}
