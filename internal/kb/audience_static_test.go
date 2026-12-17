package kb_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// RULE-18: the audience predicate is the only way a reader selects KB articles and categories. The guard parses Go and fails closed:
//   - every string-building expression (literal, + chain, fmt.Sprintf/Sprint, strings.Join of literals, in-file const) is joined into one
//     text; a text that reads kb_articles or kb_categories (FROM or JOIN, schema-qualified or not) needs the matching predicate
//     (visibility.Apply or Article; ApplyCategory or Category) in the SAME statement or on a variable that statement uses;
//   - a predicate call in another statement, in a comment, in a string, or inside a nested function literal does not count: each
//     function literal is its own scope;
//   - a SELECT whose table name is not a constant ("FROM " + name) cannot be proven and fails;
//   - a query may carry the comment `kb:authoring-query` directly above its statement, except under read/ and public/ (there the marker
//     itself is a violation). Writes (INSERT, UPDATE, DELETE FROM) are not reads.
const (
	authoringMarker = "kb:authoring-query"
	visibilityPath  = "github.com/manish96170/draqen-api/internal/kb/visibility"
)

func readerDir(rel string) bool {
	return strings.HasPrefix(rel, "read/") || strings.HasPrefix(rel, "public/")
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

func markedAbove(fset *token.FileSet, f *ast.File, q query) bool {
	if q.stmt == nil {
		return false
	}
	line := fset.Position(q.stmt.Pos()).Line
	for _, cg := range f.Comments {
		if fset.Position(cg.End()).Line == line-1 && strings.Contains(cg.Text(), authoringMarker) {
			return true
		}
	}
	return false
}

func bodies(f *ast.File) []ast.Node {
	var out []ast.Node
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			if x.Body != nil {
				out = append(out, x.Body)
			}
		case *ast.FuncLit:
			out = append(out, x.Body)
		}
		return true
	})
	return out
}

func checkScope(fset *token.FileSet, f *ast.File, rel string, sc *scope) []string {
	var out []string
	for _, q := range sc.queries {
		kinds, unprovable := tables(q.text)
		if kinds == "" && !unprovable {
			continue
		}
		if !readerDir(rel) && markedAbove(fset, f, q) {
			continue
		}
		at := rel + ":" + strconv.Itoa(fset.Position(q.pos).Line) + ": "
		if unprovable {
			out = append(out, at+"table name is not a constant, cannot prove the predicate (RULE-18)")
		}
		for _, k := range kinds {
			ok := false
			for _, p := range sc.preds {
				ok = ok || p.kind == string(k) && p.vouches(q)
			}
			if !ok {
				out = append(out, at+"query on kb_"+map[rune]string{'a': "articles", 'c': "categories"}[k]+" without its predicate on the same statement (RULE-18)")
			}
		}
	}
	return out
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
	consts, vis := constsOf(f), visibilityName(f)
	for _, b := range bodies(f) {
		out = append(out, checkScope(fset, f, rel, analyse(b, vis, consts))...)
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
