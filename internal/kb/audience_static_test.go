package kb_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb/visibility"
)

// RULE-18 structural boundary: only visibility builds reader SQL referencing KB
// tables and public views. Authoring and internal jobs may do so in the exact
// article, category, scopes and consumers packages, with a per-file header marker.
// All other packages, including future packages, may not contain protected names
// in string literals. Tests are excluded. This checks structure, not predicate
// semantics; TestMatrixAgainstRealSchema exercises those against PostgreSQL.
// It does not prove SQL supplied dynamically or assembled outside this tree safe.
// The existing fragments are the stable visibility API for future reader builders.
var (
	_ = visibility.Article
	_ = visibility.Category
)

const authoringMarker = "// kb:authoring"

// Include the actual migration name kb_audience_scopes and every kb_public_* view.
var protectedKBName = regexp.MustCompile(`(?i)kb_(articles|categories|article_versions|article_audience_scopes|audience_scopes|public_[a-z0-9_]*)`)

func authoringDir(dir string) bool {
	switch dir {
	case "article", "category", "scopes", "consumers":
		return true
	}
	return false
}

func headerMarker(f *ast.File) bool {
	for _, group := range f.Comments {
		for _, comment := range group.List {
			if comment.Pos() < f.Package && strings.TrimSpace(comment.Text) == authoringMarker {
				return true
			}
		}
	}
	return false
}

func anyMarker(f *ast.File) bool {
	for _, group := range f.Comments {
		for _, comment := range group.List {
			if strings.TrimSpace(comment.Text) == authoringMarker {
				return true
			}
		}
	}
	return false
}

// structuralViolations inspects one source file; rel is relative to internal/kb.
func structuralViolations(rel string, src []byte) []string {
	rel = filepath.ToSlash(rel)
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, parser.ParseComments)
	if err != nil {
		return []string{fmt.Sprintf("%s: cannot parse: %v", rel, err)}
	}
	dir, marked := filepath.ToSlash(filepath.Dir(rel)), headerMarker(f)
	if dir == "visibility" {
		return nil
	}
	if authoringDir(dir) {
		if !marked {
			return []string{rel + ": authoring file requires // kb:authoring in its header"}
		}
		return nil
	}
	var findings []string
	if anyMarker(f) {
		findings = append(findings, rel+": // kb:authoring is not allowed outside authoring packages")
	}
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		value, err := strconv.Unquote(lit.Value)
		if err != nil {
			findings = append(findings, fmt.Sprintf("%s:%d: invalid string literal", rel, fset.Position(lit.Pos()).Line))
		} else if protectedKBName.MatchString(value) {
			findings = append(findings, fmt.Sprintf("%s:%d: protected KB name in string literal outside visibility/authoring", rel, fset.Position(lit.Pos()).Line))
		}
		return true
	})
	return findings
}

func TestRule18StructuralBoundary(t *testing.T) {
	var findings []string
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		findings = append(findings, structuralViolations(path, data)...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("RULE-18 structural boundary:\n%s", strings.Join(findings, "\n"))
	}
}
