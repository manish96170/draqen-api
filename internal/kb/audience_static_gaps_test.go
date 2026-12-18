package kb_test

import "testing"

const markerPackage = "// kb:authoring\npackage article\n"
const visibilityImport = "import visibility \"github.com/manish96170/draqen-api/internal/kb/visibility\"\n"

func TestRule18ExportedValues(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		bad       bool
	}{
		{"exported const", "const Table = `kb_articles`", true},
		{"exported var", "var Table = `kb_categories`", true},
		{"exported struct value", "var Config = ConfigType{Table: `kb_articles`}", true},
		{"exported function literal", "func Table() string { return `kb_articles` }", true},
		{"exported method literal", "func (T) Table() string { return `kb_articles` }", true},
		{"exported const indirect", "const table = `kb_articles`\nconst Table = table", true},
		{"exported repeated const", "const ( table = `kb_articles`; Table )", true},
		{"exported function indirect", "const table = `kb_articles`\nfunc Table() string { return table }", true},
		{"exported function local value", "func Table() string { const table = `kb_articles`; return table }", true},
		{"cyclic declarations terminate", "var first = second\nvar second = first\nfunc Table() string { return first }", false},
		{"exported function formats literal", "func Table() string { return fmt.Sprintf(`%s`, `kb_articles`) }", true},
		{"unexported const", "const table = `kb_articles`", false},
		{"unexported variable", "var table = `kb_articles`", false},
		{"unexported function", "func table() string { return `kb_articles` }", false},
		{"exported function contains internal SQL but returns no name", "func Create() { _ = `kb_articles` }", false},
		{"exported unrelated value", "const Table = `other_table`", false},
		{"nested function return is not outer return", "func Create() { f := func() string { return `kb_articles` }; _ = f }", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := structuralViolations("article/service_create.go", []byte(markerPackage+tc.src))
			if (len(got) > 0) != tc.bad {
				t.Errorf("findings %v; want violation %v", got, tc.bad)
			}
		})
	}
	if got := structuralViolations("visibility/repo_predicate.go", []byte("package visibility\nconst Table = `kb_articles`")); len(got) != 0 {
		t.Errorf("visibility exemption: %v", got)
	}
}

func TestRule18CrossPackageExport(t *testing.T) {
	files := map[string]string{
		"article/service_create.go": markerPackage + "const Table = `kb_articles`",
		"read/query.go":             "package read\nimport \"example/article\"\nfunc f() { _ = article.Table }",
	}
	var findings int
	for path, source := range files {
		findings += len(structuralViolations(path, []byte(source)))
	}
	if findings == 0 {
		t.Fatal("reader importing an exported protected table name was not rejected")
	}
}

func TestRule18ReaderNamedFiles(t *testing.T) {
	for _, tc := range []struct {
		name, path, src string
		bad             bool
	}{
		{"marked reader", "article/service_get.go", markerPackage + "var q = `kb_articles`", true},
		{"unfiltered reader", "article/service_get.go", "package article\nvar q = `kb_articles`", true},
		{"reader with builder", "article/service_get.go", "package article\n" + visibilityImport + "var q = `kb_articles`\nvar _ = visibility.Apply", false},
		{"reader with aliased builder", "article/service_list.go", "package article\nimport vis \"github.com/manish96170/draqen-api/internal/kb/visibility\"\nvar q = `kb_categories`\nvar _ = vis.Category", false},
		{"import alone", "article/repo_read.go", "package article\n" + visibilityImport + "var q = `kb_articles`", true},
		{"fake package reference", "article/repo_search.go", "package article\nvar q = `kb_articles`\nvar _ = visibility.Apply", true},
		{"unrelated builder", "article/list.go", "package article\n" + visibilityImport + "var q = `kb_articles`\nvar _ = visibility.Other", true},
		{"visibility reader unfiltered", "visibility/search.go", "package visibility\nvar q = `kb_articles`", true},
		{"visibility reader marked", "visibility/read.go", "// kb:authoring\npackage visibility", true},
		{"empty reader needs no builder", "article/service_get.go", "package article\nfunc Get() {}", false},
		{"marked create", "article/service_create.go", markerPackage + "var q = `kb_articles`", false},
		{"marked update", "article/service_update.go", markerPackage + "var q = `kb_articles`", false},
		{"marked delete", "article/service_delete.go", markerPackage + "var q = `kb_articles`", false},
		{"root reader still cannot embed literal", "read/search.go", "package read\n" + visibilityImport + "var q = `kb_articles`\nvar _ = visibility.Apply", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := structuralViolations(tc.path, []byte(tc.src))
			if (len(got) > 0) != tc.bad {
				t.Errorf("findings %v; want violation %v", got, tc.bad)
			}
		})
	}
}

func TestRule18ReaderFileNames(t *testing.T) {
	for _, name := range []string{
		"get.go", "list.go", "read.go", "search.go", "suggest.go", "resolve.go", "home.go", "click.go", "public.go", "reader.go",
		"handler_get_article.go", "handler_list_articles.go", "service_get_article.go", "service_list_articles.go",
		"repo_get_article.go", "repo_list_articles.go", "repo_read_article.go", "repo_search_articles.go", "service_article_read.go",
	} {
		if !readerFile(name) {
			t.Errorf("reader file %s not recognised", name)
		}
	}
	for _, name := range []string{"service_create.go", "service_update.go", "repo_delete.go", "repo_predicate.go"} {
		if readerFile(name) {
			t.Errorf("authoring file %s misclassified", name)
		}
	}
}
