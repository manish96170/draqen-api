// Command flaglint guards feature flags (F00 RULE-30, data-model 06 17.1).
// It reads the seed rows `INSERT INTO feature_flags (...) VALUES (...)` of db/migrations/**/*.sql and the
// flags.Service calls in non-test Go code of internal/ and cmd/. Rules:
//   - flag-default-on: a seeded flag has is_enabled true; new flags default off. Operational kill
//     switches under the `platform.` prefix (F00 operational flags) are the only exception;
//   - flag-expired: expires_at of a seeded flag is before today (the code must be removed);
//   - flag-undefined: Enabled(ctx, "key") or Variant(ctx, "key", v) names a key no seed row defines;
//   - flag-key-nonconst: the key argument is computed instead of a constant.
//
// Usage: flaglint [-root DIR] [-now YYYY-MM-DD]. Output file:line: rule: message; exit 1 on findings.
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
	"time"
)

type finding struct {
	File, Rule, Msg string
	Line            int
}

func (f finding) String() string { return fmt.Sprintf("%s:%d: %s: %s", f.File, f.Line, f.Rule, f.Msg) }

type use struct {
	file, key string
	line      int
}

func scanGo(root, rel string) (uses []use, out []finding, err error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filepath.Join(root, rel), nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, nil, err
	}
	ast.Inspect(file, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "Enabled" || len(c.Args) != 2) && (sel.Sel.Name != "Variant" || len(c.Args) != 3) {
			return true
		}
		line := fset.Position(c.Pos()).Line
		switch k := c.Args[1].(type) {
		case *ast.BasicLit:
			if s, err := strconv.Unquote(k.Value); err == nil {
				uses = append(uses, use{rel, s, line})
			}
		case *ast.CallExpr, *ast.BinaryExpr:
			out = append(out, finding{rel, "flag-key-nonconst", sel.Sel.Name + " key must be a constant", line})
		}
		return true
	})
	return uses, out, nil
}

func run(root string, now time.Time) ([]finding, error) {
	var out []finding
	var uses []use
	keys := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		switch {
		case strings.HasPrefix(rel, "db/migrations/") && strings.HasSuffix(rel, ".sql"):
			fs, err := checkSeed(root, rel, now, keys)
			out = append(out, fs...)
			return err
		case strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_test.go") && !strings.Contains(rel, "testdata/") &&
			(strings.HasPrefix(rel, "internal/") || strings.HasPrefix(rel, "cmd/")) &&
			!strings.HasPrefix(rel, "internal/platform/flags/") && !strings.HasPrefix(rel, "internal/platform/testkit/") && !strings.HasPrefix(rel, "internal/gen/"):
			u, fs, err := scanGo(root, rel)
			uses, out = append(uses, u...), append(out, fs...)
			return err
		}
		return nil
	})
	for _, u := range uses {
		if !keys[u.key] {
			out = append(out, finding{u.file, "flag-undefined", "flag " + u.key + " has no feature_flags seed row", u.line})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out, err
}

func main() {
	root := flag.String("root", ".", "repository root")
	nowS := flag.String("now", "", "today as YYYY-MM-DD (default: system date)")
	flag.Parse()
	now := time.Now()
	if *nowS != "" {
		t, err := time.Parse("2006-01-02", *nowS)
		if err != nil {
			fmt.Fprintln(os.Stderr, "flaglint: bad -now:", err)
			os.Exit(2)
		}
		now = t
	}
	out, err := run(*root, now)
	if err != nil {
		fmt.Fprintln(os.Stderr, "flaglint:", err)
		os.Exit(2)
	}
	for _, f := range out {
		fmt.Println(f)
	}
	if len(out) > 0 {
		os.Exit(1)
	}
}
