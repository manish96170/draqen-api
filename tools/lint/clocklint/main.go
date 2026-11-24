// Command clocklint enforces F00 RULE-25: no wall clock or randomness shortcuts in business code.
// It flags time.Now, time.Since, time.Until, math/rand, math/rand/v2 and random uuid constructors
// in non-test code under internal/ and cmd/, except internal/platform/clock, internal/platform/ids
// and internal/gen. crypto/rand stays allowed (secrets). A row of tools/lint/lint.allow silences one finding id in one function of one file.
//
// Usage: clocklint [-root DIR] [-allow FILE]. Output file:line: rule: message; exit 1 on findings.
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

type finding struct {
	File string
	Line int
	Msg  string
	Site string // enclosing function, the scope of an allow row
	ID   string // finding id: the banned selector, e.g. time.Now
}

func (f finding) String() string { return fmt.Sprintf("%s:%d: clock: %s", f.File, f.Line, f.Msg) }

var banned = map[string]map[string]bool{
	"time":                   {"Now": true, "Since": true, "Until": true},
	"math/rand":              nil,
	"math/rand/v2":           nil,
	"github.com/google/uuid": {"New": true, "NewString": true, "NewRandom": true, "NewRandomFromReader": true, "NewV6": true, "NewV7": true},
}

func inScope(rel string) bool {
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, "testdata/") {
		return false
	}
	for _, ex := range []string{"internal/platform/clock/", "internal/platform/ids/", "internal/gen/"} {
		if strings.HasPrefix(rel, ex) {
			return false
		}
	}
	return strings.HasPrefix(rel, "internal/") || strings.HasPrefix(rel, "cmd/")
}

func checkFile(root, rel string) ([]finding, error) {
	fset, file, err := lintkit.Parse(root, rel)
	if err != nil {
		return nil, err
	}
	im := lintkit.ImportsOf(file)
	var out []finding
	hit := func(n ast.Node, imp, name string) {
		out = append(out, finding{rel, fset.Position(n.Pos()).Line, imp + "." + name + " outside clock/ids; use platform/clock or platform/ids", lintkit.FuncAt(file, n.Pos()), imp + "." + name})
	}
	for _, p := range im.Dot {
		if set, bad := banned[p]; bad && set == nil {
			out = append(out, finding{rel, 1, "dot import of " + p + " outside clock/ids", "-", "dot-import " + p})
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok {
				if imp := im.Pkg(id); imp != "" {
					if set, bad := banned[imp]; bad && (set == nil || set[x.Sel.Name]) {
						hit(x, imp, x.Sel.Name)
					}
				}
			}
		case *ast.Ident:
			for _, imp := range im.Dot {
				if set := banned[imp]; x.Obj == nil && set != nil && set[x.Name] {
					hit(x, imp, x.Name)
				}
			}
		}
		return true
	})
	return out, nil
}

func run(root, allowFile string) ([]finding, error) {
	allow, err := lintkit.LoadAllow(root, allowFile, "clocklint")
	if err != nil {
		return nil, err
	}
	if err := lintkit.CheckGrowth(root, "lint.allow", allow.Rows); err != nil {
		return nil, err
	}
	var out []finding
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() || !inScope(rel) {
			return nil
		}
		fs, err := checkFile(root, rel)
		for _, f := range fs {
			if !allow.Match(rel, f.Site, f.ID) {
				out = append(out, f)
			}
		}
		return err
	})
	if err == nil {
		for _, r := range allow.StaleRows() {
			out = append(out, finding{r.Path, 0, "stale allow row in " + allowFile + ": no " + r.ID + " finding left in " + r.Site + ", remove or shrink the row", r.Site, r.ID})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out, err
}

func main() {
	root := flag.String("root", ".", "repository root")
	allow := flag.String("allow", "tools/lint/lint.allow", "allow-list (relative to root)")
	flag.Parse()
	out, err := run(*root, *allow)
	if err != nil {
		fmt.Fprintln(os.Stderr, "clocklint:", err)
		os.Exit(2)
	}
	for _, f := range out {
		fmt.Println(f)
	}
	if len(out) > 0 {
		os.Exit(1)
	}
}
