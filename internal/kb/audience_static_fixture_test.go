package kb_test

import "testing"

func TestRule18StructuralFixtures(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"cross-file constant", "const query = `SELECT * FROM kb_articles`"},
		{"incremental append", "func f() { q := `SELECT * FROM `; q += `kb_articles`; _ = q }"},
		{"predicate after query", "func f() { _ = `SELECT * FROM kb_articles`; visibility.Apply(b, v, `a`) }"},
		{"unused predicate builder", "func f() { _ = visibility.Apply(b, v, `a`); db.Query(b, `SELECT * FROM kb_articles`) }"},
		{"inline SQL comment", "const query = `SELECT * FROM /* comment */ kb_articles`"},
		{"SQL line comment in literal", "const query = `SELECT 1 -- from kb_articles`"},
		{"mixed case", "const query = `SELECT * FROM KB_ArTiClEs`"},
		{"schema qualified", "const query = `SELECT * FROM public.kb_categories`"},
		{"quoted identifier", "const query = `SELECT * FROM public.\"kb_article_versions\"`"},
		{"sprintf", "func f() { _ = fmt.Sprintf(`SELECT * FROM %s`, `kb_articles`) }"},
		{"strings join", "func f() { _ = strings.Join([]string{`SELECT * FROM`, `kb_categories`}, ` `) }"},
		{"scopes requested name", "const query = `kb_article_audience_scopes`"},
		{"scopes actual migration name", "const query = `kb_audience_scopes`"},
		{"public articles view", "const query = `kb_public_articles`"},
		{"public categories view", "const query = `kb_public_categories`"},
		{"public redirects view", "const query = `kb_public_redirects`"},
		{"semicolon marker bypass", "func f() {\n// kb:authoring-query\n_ = `SELECT 1`; _ = `SELECT * FROM kb_articles`\n}"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, dir := range []string{".", "read", "public", "http", "future"} {
				src := []byte("package sample\n" + tc.body)
				if got := structuralViolations(dir+"/reader.go", src); len(got) == 0 {
					t.Errorf("%s: unmarked reader accepted", dir)
				}
			}
			for _, dir := range []string{"article", "category", "scopes", "consumers"} {
				src := []byte("// kb:authoring\npackage sample\n" + tc.body)
				if got := structuralViolations(dir+"/service_create.go", src); len(got) != 0 {
					t.Errorf("%s: marked authoring rejected: %v", dir, got)
				}
			}
		})
	}
}

func TestRule18CrossFileAndMarkers(t *testing.T) {
	files := map[string]string{
		"read/constants.go": "package read\nconst table = `kb_articles`",
		"read/query.go":     "package read\nfunc f() { _ = `SELECT * FROM ` + table }",
	}
	var count int
	for path, src := range files {
		count += len(structuralViolations(path, []byte(src)))
	}
	if count == 0 {
		t.Fatal("cross-file constant was not rejected")
	}
	for _, tc := range []struct {
		name, path, src string
		bad             bool
	}{
		{"unmarked authoring", "article/service_create.go", "package article\nvar q = `kb_articles`", true},
		{"unmarked empty authoring", "category/doc.go", "package category", true},
		{"marker after package", "article/service_create.go", "package article\n// kb:authoring\nvar q = `kb_articles`", true},
		{"marker not a whole comment", "article/service_create.go", "// kb:authoring-query\npackage article", true},
		{"reader marker", "read/query.go", "// kb:authoring\npackage read", true},
		{"reader marker in function", "read/query.go", "package read\nfunc f() {\n// kb:authoring\n_ = 1\n}", true},
		{"reader marker above two statements", "read/query.go", "package read\nfunc f() {\n// kb:authoring\n_ = 1; _ = `kb_articles`\n}", true},
		{"unknown marker", "future/query.go", "// kb:authoring\npackage future", true},
		{"nested authoring is not allowlisted", "article/sub/service.go", "// kb:authoring\npackage sub\nvar q = `kb_articles`", true},
		{"go comment ignored", "read/query.go", "package read\n// -- from kb_articles\nfunc f() {}", false},
		{"visibility allowed", "visibility/repo.go", "package visibility\nvar q = `kb_articles`", false},
		{"non-KB literal allowed", "read/query.go", "package read\nvar q = `SELECT * FROM other_table`", false},
		{"test files excluded", "read/query_test.go", "package read\nvar q = `kb_articles`", false},
		{"invalid Go fails", "read/query.go", "not a Go file", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := structuralViolations(tc.path, []byte(tc.src))
			if (len(got) != 0) != tc.bad {
				t.Errorf("findings %v; want violation %v", got, tc.bad)
			}
		})
	}
}
