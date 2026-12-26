// Command visibilitytestonly keeps the test-support constructors of internal/platform/visibility (TestOnly*) out of production code.
// Rule test-only-constructor: a non-test .go file other than internal/platform/visibility itself and internal/platform/testkit may not
// reference visibility.TestOnly*, and no file may dot-import the visibility package (which would hide the reference).
//
// Rule linkname: a linkname directive (a comment line that after trimming starts with the word go:linkname, any spacing) is rejected in
// every non-test .go file of the repository, and in a test file when its text names internal/platform/visibility, unless the file is in
// allowLinkname. Rule native-code: a .s file or import "C" is rejected unless the path is in allowNative. Both lists start empty.
// Covered: the linkname route to the TestOnly* symbols and the assembly and cgo routes. Not covered: reflect/unsafe tricks on struct
// layout, a go:linkname spelled in a generated file outside the walked tree, and code in other modules.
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
	return fmt.Sprintf("%s:%d: visibilitytestonly: %s", f.File, f.Line, f.Msg)
}

// allowLinkname and allowNative are the reviewed exceptions, by repository path with a reason each. Empty on purpose.
var (
	allowLinkname = map[string]string{}
	allowNative   = map[string]string{}
)

func linknameLines(f *ast.File, fset *token.FileSet) (lines []int, texts []string) {
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			body := strings.TrimPrefix(c.Text, "//")
			body = strings.TrimSuffix(strings.TrimPrefix(body, "*"), "*/")
			for i, l := range strings.Split(body, "\n") {
				if t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "*")); strings.HasPrefix(t, "go:linkname") {
					lines = append(lines, fset.Position(c.Pos()).Line+i)
					texts = append(texts, t)
				}
			}
		}
	}
	return
}

func exempt(rel string) bool {
	return strings.HasSuffix(rel, "_test.go") || strings.HasPrefix(rel, "internal/platform/visibility/") || strings.HasPrefix(rel, "internal/platform/testkit/")
}

func scanFile(root, rel string) ([]finding, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(root, rel), nil, parser.SkipObjectResolution|parser.ParseComments)
	if err != nil {
		return nil, err
	}
	var out []finding
	names := map[string]bool{}
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		if p == "C" && allowNative[rel] == "" {
			out = append(out, finding{rel, fset.Position(im.Pos()).Line, `import "C" (cgo) outside the allow-list`})
		}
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
	test := strings.HasSuffix(rel, "_test.go")
	ls, ts := linknameLines(f, fset)
	for i, t := range ts {
		switch {
		case allowLinkname[rel] != "":
		case !test, strings.Contains(t, "internal/platform/visibility") && !strings.HasPrefix(rel, "internal/platform/visibility/"):
			out = append(out, finding{rel, ls[i], "go:linkname directive outside the allow-list"})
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

// ignoredDir lists the directories the Go tool itself ignores (a leading dot or underscore, testdata) plus vendor, node_modules and .git.
func ignoredDir(n string) bool {
	return strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") || n == "testdata" || n == "vendor" || n == "node_modules"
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
			if rel != "." && ignoredDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(rel, ".s") && allowNative[rel] == "" {
			out = append(out, finding{rel, 1, "assembly file outside the allow-list"})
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
