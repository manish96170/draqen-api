package kb_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// RULE-18: the audience predicate is the only way a reader selects published articles. A non-test Go file under internal/kb that reads
// kb_articles (FROM or JOIN) must either call the visibility predicate (visibility.Apply or visibility.Article) or carry the marker
// `kb:authoring-query` for authoring and job queries (drafts, review queue, due publications). The directories read/ and public/ are
// reader code: the marker does not excuse them. The predicate package itself is exempt.
const authoringMarker = "kb:authoring-query"

var (
	readsArticles = regexp.MustCompile(`(?i)\b(from|join)\s+kb_articles\b`)
	usesPredicate = regexp.MustCompile(`\bvisibility\.(Apply|Article)\(`)
)

func readerDir(rel string) bool {
	return strings.HasPrefix(rel, "read/") || strings.HasPrefix(rel, "public/")
}

// violation returns the finding for one file or "".
func violation(rel, src string) string {
	if strings.HasPrefix(rel, "visibility/") || strings.HasSuffix(rel, "_test.go") || !readsArticles.MatchString(src) {
		return ""
	}
	if usesPredicate.MatchString(src) {
		return ""
	}
	if strings.Contains(src, authoringMarker) && !readerDir(rel) {
		return ""
	}
	return rel + ": reads kb_articles without visibility.Apply (RULE-18)"
}

func TestRule18EveryArticleReadGoesThroughThePredicate(t *testing.T) {
	var bad []string
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		if v := violation(filepath.ToSlash(p), string(data)); v != "" {
			bad = append(bad, v)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(bad) > 0 {
		t.Fatalf("%s", strings.Join(bad, "\n"))
	}
}

func TestRule18DetectorSelfCheck(t *testing.T) {
	const q = "SELECT id FROM kb_articles a WHERE a.workspace_id = $1"
	tests := []struct {
		name, rel, src string
		bad            bool
	}{
		{"raw reader select", "read/search.go", q, true},
		{"join is a read", "http/list.go", "x JOIN kb_articles a ON 1=1", true},
		{"lower case", "http/list.go", "select 1 from kb_articles", true},
		{"through Apply", "read/search.go", q + "\nvisibility.Apply(b, v, \"a\")", false},
		{"through Article", "read/search.go", q + "\nvisibility.Article(v, \"a\")", false},
		{"authoring marker", "article/list.go", "// kb:authoring-query\n" + q, false},
		{"marker does not excuse reader dirs", "read/search.go", "// kb:authoring-query\n" + q, true},
		{"marker does not excuse public", "public/article.go", "// kb:authoring-query\n" + q, true},
		{"predicate package exempt", "visibility/repo_predicate.go", q, false},
		{"test files exempt", "read/search_test.go", q, false},
		{"no kb_articles", "read/home.go", "SELECT 1 FROM kb_categories", false},
		{"column name is not a table", "read/x.go", "SELECT from_kb_articles", false},
	}
	for _, tc := range tests {
		if got := violation(tc.rel, tc.src) != ""; got != tc.bad {
			t.Errorf("%s: violation=%v, want %v", tc.name, got, tc.bad)
		}
	}
}
