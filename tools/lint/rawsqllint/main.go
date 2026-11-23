// Command rawsqllint keeps raw SQL on the sanctioned paths (F00 RULE-3, 8.x tables used; ADR-011).
// Rules, over non-test code of internal/ and cmd/ (internal/gen excluded):
//   - guc: the strings app.workspace_id, set_config( and SET LOCAL appear only in internal/platform/db;
//   - platform-table: SQL text naming outbox, change_log, workspace_sync, idempotency_keys,
//     rate_limit_buckets, usage_counters or consumer_inbox appears only in internal/platform;
//   - sql-sink: outside internal/platform, Query/QueryRow/Exec (and Context or Prepare variants) never
//     receive a string literal, a concatenation or fmt.Sprintf; SQL comes from sqlc output or sqlb.
//
// Usage: rawsqllint [-root DIR] [-allow FILE]. Output file:line: rule: message; exit 1 on findings.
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
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type finding struct {
	File, Rule, Msg string
	Line            int
}

func (f finding) String() string { return fmt.Sprintf("%s:%d: %s: %s", f.File, f.Line, f.Rule, f.Msg) }

var (
	sqlLike = regexp.MustCompile(`(?is)^\s*(select\b.+\bfrom\b|insert\s+into\b|update\b.+\bset\b|delete\s+from\b|with\b.+\bselect\b|lock\s+table\b|truncate\b)`)
	tables  = regexp.MustCompile(`(?i)\b(outbox|change_log|workspace_sync|idempotency_keys|rate_limit_buckets|usage_counters|consumer_inbox)\b`)
	guc     = regexp.MustCompile(`(?i)app\.workspace_id|set_config\(|\bset\s+local\b`)
	sinks   = map[string]bool{"Query": true, "QueryRow": true, "Exec": true, "QueryContext": true, "QueryRowContext": true, "ExecContext": true, "Prepare": true, "PrepareContext": true}
)

func inScope(rel string) bool {
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, "testdata/") || strings.HasPrefix(rel, "internal/gen/") {
		return false
	}
	return strings.HasPrefix(rel, "internal/") || strings.HasPrefix(rel, "cmd/")
}

func rawArg(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.BasicLit:
		return x.Kind == token.STRING
	case *ast.BinaryExpr:
		return x.Op == token.ADD
	case *ast.CallExpr:
		sel, ok := x.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		id, _ := sel.X.(*ast.Ident)
		return id != nil && id.Name == "fmt" && sel.Sel.Name == "Sprintf"
	}
	return false
}

func checkFile(root, rel string) ([]finding, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filepath.Join(root, rel), nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	platform := strings.HasPrefix(rel, "internal/platform/")
	inDB := strings.HasPrefix(rel, "internal/platform/db/")
	var out []finding
	add := func(n ast.Node, rule, msg string) {
		out = append(out, finding{rel, rule, msg, fset.Position(n.Pos()).Line})
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BasicLit:
			s, err := strconv.Unquote(x.Value)
			if x.Kind != token.STRING || err != nil {
				return true
			}
			if !inDB && guc.MatchString(s) {
				add(x, "guc", "tenant GUC handling belongs to internal/platform/db")
			}
			if !platform && sqlLike.MatchString(s) && tables.MatchString(s) {
				add(x, "platform-table", "platform table "+tables.FindString(s)+" is touched only through internal/platform packages")
			}
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok || platform || !sinks[sel.Sel.Name] {
				return true
			}
			for i := 0; i < len(x.Args) && i < 2; i++ {
				if rawArg(x.Args[i]) {
					add(x, "sql-sink", sel.Sel.Name+" receives inline SQL; use sqlc output or sqlb")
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
		if len(p) >= 4 && strings.TrimSpace(p[0]) == "rawsqllint" && strings.Contains(p[2], "reason:") {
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
		fmt.Fprintln(os.Stderr, "rawsqllint:", err)
		os.Exit(2)
	}
	for _, f := range out {
		fmt.Println(f)
	}
	if len(out) > 0 {
		os.Exit(1)
	}
}
