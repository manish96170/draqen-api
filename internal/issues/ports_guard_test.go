package issues

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoMockUseOutsideIssues fails when a non-test Go file outside internal/issues refers to the issues mocks (MockPorts or Mock*),
// so a mock can never be wired into production code.
func TestNoMockUseOutsideIssues(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(root, "internal", "issues") + string(filepath.Separator)
	const imp = "github.com/manish96170/draqen-api/internal/issues"
	scanned := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			if n := d.Name(); n == ".git" || n == "node_modules" || n == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.HasPrefix(path, own) {
			return nil
		}
		f, perr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if perr != nil {
			return nil
		}
		scanned++
		for _, name := range mockRefs(f, imp) {
			t.Errorf("%s references issues.%s; mocks are for tests only", strings.TrimPrefix(path, root+string(filepath.Separator)), name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scanned < 100 {
		t.Fatalf("scanned only %d files: the guard is not looking at the module", scanned)
	}
}

func mockRefs(f *ast.File, imp string) []string {
	local := ""
	for _, s := range f.Imports {
		if strings.Trim(s.Path.Value, `"`) != imp {
			continue
		}
		local = "issues"
		if s.Name != nil {
			local = s.Name.Name
		}
	}
	if local == "" {
		return nil
	}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == local && strings.HasPrefix(sel.Sel.Name, "Mock") {
				out = append(out, sel.Sel.Name)
			}
		}
		return true
	})
	return out
}

func TestMockRefsDetects(t *testing.T) {
	src := `package x
import iss "github.com/manish96170/draqen-api/internal/issues"
var _ = iss.MockPorts
var _ iss.Ports
`
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := mockRefs(f, "github.com/manish96170/draqen-api/internal/issues"); len(got) != 1 || got[0] != "MockPorts" {
		t.Fatalf("got %v", got)
	}
}
