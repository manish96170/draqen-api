// Command visibilitytestonly keeps the test-support constructors of internal/platform/visibility (TestOnly*) out of production code.
// Rule test-only-constructor: a non-test .go file other than internal/platform/visibility itself and internal/platform/testkit may not
// reference visibility.TestOnly*, and no file may dot-import the visibility package (which would hide the reference).
//
// Usage: visibilitytestonly [-root DIR]. Output file:line: visibilitytestonly: rule: message; exit 1 on findings, 2 on an error.
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const visPkg = "github.com/manish96170/draqen-api/internal/platform/visibility"

type finding struct {
	File string
	Line int
	Msg  string
}

func (f finding) String() string {
	return fmt.Sprintf("%s:%d: visibilitytestonly: test-only-constructor: %s", f.File, f.Line, f.Msg)
}

func exempt(rel string) bool {
	return strings.HasSuffix(rel, "_test.go") || strings.HasPrefix(rel, "internal/platform/visibility/") || strings.HasPrefix(rel, "internal/platform/testkit/")
}

func scanFile(root, rel string) ([]finding, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(root, rel), nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var out []finding
	names := map[string]bool{}
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		if p != visPkg {
			continue
		}
		switch {
		case im.Name != nil && im.Name.Name == ".":
			out = append(out, finding{rel, fset.Position(im.Pos()).Line, "dot import of the visibility package"})
		case im.Name != nil:
			names[im.Name.Name] = true
		default:
			names["visibility"] = true
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok && strings.HasPrefix(s.Sel.Name, "TestOnly") {
			if id, ok := s.X.(*ast.Ident); ok && names[id.Name] && !exempt(rel) {
				out = append(out, finding{rel, fset.Position(s.Pos()).Line, "visibility." + s.Sel.Name + " is for tests and internal/platform/testkit only"})
			}
		}
		return true
	})
	return out, nil
}

func run(root string) ([]finding, error) {
	var out []finding
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == ".git" || d.Name() == "testdata" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") {
			return nil
		}
		fs, err := scanFile(root, rel)
		out = append(out, fs...)
		return err
	})
	sort.Slice(out, func(i, j int) bool {
		return out[i].File < out[j].File || out[i].File == out[j].File && out[i].Line < out[j].Line
	})
	return out, err
}

func main() {
	root := flag.String("root", ".", "repository root")
	flag.Parse()
	out, err := run(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "visibilitytestonly:", err)
		os.Exit(2)
	}
	for _, f := range out {
		fmt.Println(f)
	}
	if len(out) > 0 {
		os.Exit(1)
	}
}
