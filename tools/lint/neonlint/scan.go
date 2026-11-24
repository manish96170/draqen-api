package main

import (
	"go/ast"
	"go/constant"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

const pgxPrefix = "github.com/jackc/pgx/v5"

var pgxBanned = map[string]string{
	"Prepare":             "pgx Prepare creates a named prepared statement (breaks transaction pooling)",
	"Deallocate":          "pgx Deallocate manages named prepared statements",
	"DeallocateAll":       "pgx DeallocateAll manages named prepared statements",
	"WaitForNotification": "WaitForNotification needs a LISTEN session",
}

func inScope(rel string) bool {
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, "testdata/") {
		return false
	}
	for _, ex := range []string{"internal/gen/", "internal/platform/migrate/", "internal/platform/testkit/", "internal/testkit/", "cmd/dq/"} {
		if strings.HasPrefix(rel, ex) {
			return false
		}
	}
	return strings.HasPrefix(rel, "internal/") || strings.HasPrefix(rel, "cmd/")
}

func (r *run) goFiles() error {
	tw, err := typedkit.Load(r.root, inScope)
	if err != nil {
		return err
	}
	for _, p := range tw.Pkgs {
		for i, f := range p.Files {
			rel := p.Rels[i]
			ast.Inspect(f, func(n ast.Node) bool {
				e, ok := n.(ast.Expr)
				if !ok {
					return true
				}
				if tv, ok := p.Info.Types[e]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
					for _, st := range statements(constant.StringVal(tv.Value)) {
						for _, m := range requestPathIssues(st) {
							r.add(rel, tw.Fset.Position(e.Pos()).Line, m)
						}
					}
					return false
				}
				if sel, ok := e.(*ast.SelectorExpr); ok {
					if m := pgxMisuse(p, f, sel); m != "" {
						r.add(rel, tw.Fset.Position(sel.Pos()).Line, m)
					}
				}
				return true
			})
		}
	}
	return nil
}

func pgxMisuse(p *typedkit.Pkg, _ *ast.File, sel *ast.SelectorExpr) string {
	msg := pgxBanned[sel.Sel.Name]
	if msg == "" {
		return ""
	}
	if o := p.Info.Uses[sel.Sel]; o != nil && o.Pkg() != nil && strings.HasPrefix(o.Pkg().Path(), pgxPrefix) {
		return msg
	}
	if id, ok := sel.X.(*ast.Ident); ok && strings.HasPrefix(p.PkgOf(id), pgxPrefix) {
		return msg
	}
	return ""
}

func (r *run) migrations() error {
	dir := filepath.Join(r.root, "db", "migrations")
	if _, err := os.Stat(dir); err != nil {
		return nil
	}
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".sql") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(r.root, p)
		for _, h := range migrationIssues(string(b)) {
			r.add(filepath.ToSlash(rel), h.line, h.msg)
		}
		return nil
	})
}
