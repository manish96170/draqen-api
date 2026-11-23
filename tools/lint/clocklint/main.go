// Command clocklint enforces F00 RULE-25: no wall clock or randomness shortcuts in business code.
// It flags time.Now, time.Since, time.Until, math/rand, math/rand/v2 and random uuid constructors
// in non-test code under internal/ and cmd/, except internal/platform/clock, internal/platform/ids
// and internal/gen. crypto/rand stays allowed (secrets). Rows of tools/lint/lint.allow silence a file.
//
// Usage: clocklint [-root DIR] [-allow FILE]. Output file:line: rule: message; exit 1 on findings.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

type finding struct {
	File string
	Line int
	Msg  string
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
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filepath.Join(root, rel), nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, im := range file.Imports {
		p := strings.Trim(im.Path.Value, `"`)
		n := path.Base(p)
		if n == "v2" {
			n = path.Base(path.Dir(p))
		}
		if im.Name != nil {
			n = im.Name.Name
		}
		names[n] = p
	}
	var out []finding
	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		imp := names[id.Name]
		set, bad := banned[imp]
		if bad && (set == nil || set[sel.Sel.Name]) {
			out = append(out, finding{rel, fset.Position(sel.Pos()).Line, imp + "." + sel.Sel.Name + " outside clock/ids; use platform/clock or platform/ids"})
		}
		return true
	})
	return out, nil
}

func loadAllow(root, file string) map[string]bool {
	allow := map[string]bool{}
	f, err := os.Open(filepath.Join(root, file))
	if err != nil {
		return allow
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		p := strings.Split(sc.Text(), "|")
		if len(p) >= 4 && strings.TrimSpace(p[0]) == "clocklint" && strings.Contains(p[2], "reason:") {
			allow[strings.TrimSpace(p[1])] = true
		}
	}
	return allow
}

func run(root, allowFile string) ([]finding, error) {
	allow := loadAllow(root, allowFile)
	var out []finding
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() || !inScope(rel) || allow[rel] {
			return nil
		}
		fs, err := checkFile(root, rel)
		out = append(out, fs...)
		return err
	})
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
