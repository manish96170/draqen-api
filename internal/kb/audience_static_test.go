package kb_test

import (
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
)

// RULE-18: the audience predicate is the only way a reader selects KB articles and categories. The check parses Go (no text matching on
// source): every string literal that reads kb_articles or kb_categories (FROM or JOIN) needs an actual call of the matching predicate
// (visibility.Apply or Article for articles, ApplyCategory or Category for categories) inside the same function. Comments are ignored.
// An authoring or job query may carry the comment `kb:authoring-query` directly above its statement; the marker exempts only that
// statement and is itself a violation under read/ and public/. A query held in a package-level declaration cannot be matched to a call
// and needs the marker too.
const (
	authoringMarker = "kb:authoring-query"
	visibilityPath  = "github.com/manish96170/draqen-api/internal/kb/visibility"
)

var (
	readsArticles   = regexp.MustCompile(`(?i)\b(from|join)\s+kb_articles\b`)
	readsCategories = regexp.MustCompile(`(?i)\b(from|join)\s+kb_categories\b`)
)

func readerDir(rel string) bool {
	return strings.HasPrefix(rel, "read/") || strings.HasPrefix(rel, "public/")
}

// violations parses one non-test file and returns its findings.
func violations(rel, src string) []string {
	if strings.HasPrefix(rel, "visibility/") || strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, parser.ParseComments)
	if err != nil {
		return []string{rel + ": does not parse: " + err.Error()}
	}
	var out []string
	vis := visibilityName(f)
	for _, d := range f.Decls {
		out = append(out, checkDecl(fset, f, rel, d, vis)...)
	}
	if readerDir(rel) {
		for _, cg := range f.Comments {
			if strings.Contains(cg.Text(), authoringMarker) {
				out = append(out, rel+":"+strconv.Itoa(fset.Position(cg.Pos()).Line)+": "+authoringMarker+" is not allowed in a reader directory")
			}
		}
	}
	return out
}

func visibilityName(f *ast.File) string {
	for _, im := range f.Imports {
		if p, _ := strconv.Unquote(im.Path.Value); p == visibilityPath {
			if im.Name != nil {
				return im.Name.Name
			}
			return "visibility"
		}
	}
	return ""
}

// calls returns the predicate functions invoked anywhere inside n.
func calls(n ast.Node, vis string) map[string]bool {
	got := map[string]bool{}
	ast.Inspect(n, func(x ast.Node) bool {
		if c, ok := x.(*ast.CallExpr); ok && vis != "" {
			if s, ok := c.Fun.(*ast.SelectorExpr); ok {
				if id, ok := s.X.(*ast.Ident); ok && id.Name == vis {
					got[s.Sel.Name] = true
				}
			}
		}
		return true
	})
	return got
}

func checkDecl(fset *token.FileSet, f *ast.File, rel string, d ast.Decl, vis string) []string {
	used := calls(d, vis)
	var out []string
	walk(d, func(lit *ast.BasicLit, stmt ast.Node) {
		s, err := strconv.Unquote(lit.Value)
		if err != nil {
			return
		}
		need := ""
		switch {
		case readsArticles.MatchString(s) && !used["Apply"] && !used["Article"]:
			need = "kb_articles needs visibility.Apply or Article"
		case readsCategories.MatchString(s) && !used["ApplyCategory"] && !used["Category"]:
			need = "kb_categories needs visibility.ApplyCategory or Category"
		default:
			return
		}
		if !markedAbove(fset, f, stmt) {
			out = append(out, rel+":"+strconv.Itoa(fset.Position(lit.Pos()).Line)+": "+need+" in the same function (RULE-18)")
		}
	})
	return out
}

// walk calls fn for every string literal of d with its innermost enclosing statement (or the declaration itself).
func walk(d ast.Decl, fn func(*ast.BasicLit, ast.Node)) {
	var stack []ast.Node
	ast.Inspect(d, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			fn(lit, innermost(stack))
		}
		return true
	})
}

func innermost(stack []ast.Node) ast.Node {
	for i := len(stack) - 1; i >= 0; i-- {
		if _, ok := stack[i].(ast.Stmt); ok {
			return stack[i]
		}
	}
	return stack[0]
}

func markedAbove(fset *token.FileSet, f *ast.File, stmt ast.Node) bool {
	line := fset.Position(stmt.Pos()).Line
	for _, cg := range f.Comments {
		if fset.Position(cg.End()).Line == line-1 && strings.Contains(cg.Text(), authoringMarker) {
			return true
		}
	}
	return false
}

func TestRule18EveryReaderQueryGoesThroughThePredicate(t *testing.T) {
	var bad []string
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		bad = append(bad, violations(filepath.ToSlash(p), string(data))...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(bad) > 0 {
		t.Fatalf("%s", strings.Join(bad, "\n"))
	}
}
