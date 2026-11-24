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
	"flag"
	"fmt"
	"go/ast"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

type finding struct {
	File, Rule, Msg string
	Line            int
	Site            string // enclosing function, the scope of an allow row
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

func checkFile(root, rel string) ([]finding, error) {
	fset, file, err := lintkit.Parse(root, rel)
	if err != nil {
		return nil, err
	}
	im := lintkit.ImportsOf(file)
	platform := strings.HasPrefix(rel, "internal/platform/")
	inDB := strings.HasPrefix(rel, "internal/platform/db/")
	var out []finding
	add := func(n ast.Node, rule, msg string) {
		out = append(out, finding{rel, rule, msg, fset.Position(n.Pos()).Line, lintkit.FuncAt(file, n.Pos())})
	}
	text := func(n ast.Node, s string) {
		if !inDB && guc.MatchString(s) {
			add(n, "guc", "tenant GUC handling belongs to internal/platform/db")
		}
		if !platform && sqlLike.MatchString(s) && tables.MatchString(s) {
			add(n, "platform-table", "platform table "+tables.FindString(s)+" is touched only through internal/platform packages")
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BasicLit, *ast.BinaryExpr:
			if s, ok := fold(x.(ast.Expr)); ok {
				text(x, s)
				return false
			}
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok || !sinks[sel.Sel.Name] || sinkExempt(rel) {
				return true
			}
			for i := 0; i < len(x.Args) && i < 2; i++ {
				if rawArg(x.Args[i], im, 0) {
					add(x, "sql-sink", sel.Sel.Name+" receives inline SQL; use sqlc output or sqlb")
				}
			}
		}
		return true
	})
	return out, nil
}

// sinkExempt lists the platform packages that own the connection and migrations and so execute SQL text.
func sinkExempt(rel string) bool {
	for _, p := range []string{"internal/platform/db/", "internal/platform/migrate/", "internal/platform/sqlb/"} {
		if strings.HasPrefix(rel, p) {
			return true
		}
	}
	return false
}

func run(root, allowFile string) ([]finding, error) {
	allow, err := lintkit.LoadAllow(root, allowFile, "rawsqllint")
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
			if !allow.Match(rel, f.Site, f.Rule) {
				out = append(out, f)
			}
		}
		return err
	})
	if err == nil {
		for _, r := range allow.StaleRows() {
			out = append(out, finding{File: r.Path, Rule: "stale-allow", Msg: "allow row in " + allowFile + " hides no " + r.ID + " finding in " + r.Site + ": remove or shrink it"})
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
