// Command authzlint checks that code reaches authorization only through the authz.Authorizer facade
// (ADR-008, F00 2.2 platform/authz). Rules over non-test code of internal/ (internal/platform/authz excluded):
//   - decision-forge: no authz.Decision literal with Allow: true outside internal/platform/testkit;
//   - atom-const: the atom argument of Can, Require, Plan and Explain is a constant (literal, constant
//     identifier or selector), never a call, concatenation or fmt.Sprintf, so every atom is greppable;
//   - result-dropped: Require is never used as a bare statement and Can never has its Decision assigned to _.
//
// Usage: authzlint [-root DIR] [-allow FILE]. Output file:line: rule: message; exit 1 on findings.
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
	"path/filepath"
	"sort"
	"strings"
)

type finding struct {
	File, Rule, Msg string
	Line            int
}

func (f finding) String() string { return fmt.Sprintf("%s:%d: %s: %s", f.File, f.Line, f.Rule, f.Msg) }

// arity is the argument count of each facade method; the atom is always argument 2.
var arity = map[string]int{"Can": 4, "Require": 5, "Plan": 3, "Explain": 4}

func inScope(rel string) bool {
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, "testdata/") {
		return false
	}
	return strings.HasPrefix(rel, "internal/") && !strings.HasPrefix(rel, "internal/platform/authz/") && !strings.HasPrefix(rel, "internal/gen/")
}

func facadeCall(e ast.Expr) (string, *ast.CallExpr) {
	c, ok := e.(*ast.CallExpr)
	if !ok {
		return "", nil
	}
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", nil
	}
	if n, known := arity[sel.Sel.Name]; !known || n != len(c.Args) {
		return "", nil
	}
	return sel.Sel.Name, c
}

func isDecisionType(e ast.Expr) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, _ := sel.X.(*ast.Ident)
	return id != nil && id.Name == "authz" && sel.Sel.Name == "Decision"
}

func checkFile(root, rel string) ([]finding, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filepath.Join(root, rel), nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var out []finding
	add := func(n ast.Node, rule, msg string) {
		out = append(out, finding{rel, rule, msg, fset.Position(n.Pos()).Line})
	}
	testkit := strings.HasPrefix(rel, "internal/platform/testkit/")
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CompositeLit:
			if !testkit && isDecisionType(x.Type) {
				for _, el := range x.Elts {
					kv, ok := el.(*ast.KeyValueExpr)
					k, _ := kv.Key.(*ast.Ident)
					v, _ := kv.Value.(*ast.Ident)
					if ok && k != nil && v != nil && k.Name == "Allow" && v.Name == "true" {
						add(x, "decision-forge", "authz.Decision{Allow: true} built outside the authz engine")
					}
				}
			}
		case *ast.ExprStmt:
			if name, c := facadeCall(x.X); name == "Require" {
				add(c, "result-dropped", "Require error is dropped")
			}
		case *ast.AssignStmt:
			if id, ok := x.Lhs[0].(*ast.Ident); ok && id.Name == "_" && len(x.Rhs) == 1 {
				if name, c := facadeCall(x.Rhs[0]); name == "Can" {
					add(c, "result-dropped", "Can Decision is discarded")
				}
			}
		case *ast.CallExpr:
			if name, c := facadeCall(x); name != "" {
				switch a := c.Args[2].(type) {
				case *ast.BasicLit, *ast.Ident, *ast.SelectorExpr:
				default:
					add(a, "atom-const", name+" atom must be a constant, not a computed value")
				}
			}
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
		if len(p) >= 4 && strings.TrimSpace(p[0]) == "authzlint" && strings.Contains(p[2], "reason:") {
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
		fmt.Fprintln(os.Stderr, "authzlint:", err)
		os.Exit(2)
	}
	for _, f := range out {
		fmt.Println(f)
	}
	if len(out) > 0 {
		os.Exit(1)
	}
}
