package main

import (
	"go/ast"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

const pgxPrefix = "github.com/jackc/pgx/v5"

var pgxBanned = map[string]string{
	"Prepare":             "pgx Prepare creates a named prepared statement (breaks transaction pooling and pins rds-proxy connections)",
	"Deallocate":          "pgx Deallocate manages named prepared statements",
	"DeallocateAll":       "pgx DeallocateAll manages named prepared statements",
	"WaitForNotification": "WaitForNotification needs a LISTEN session",
}

func inScope(rel string) bool {
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, "testdata/") {
		return false
	}
	// the files of the partition job that run DDL on the owner connection (F00-U67, ddl.go and the re-homing and the drop job included): CREATE TABLE ... PARTITION OF takes literal bounds and GRANT is not a verb a
	// run-time chain may start with, so, like internal/platform/migrate, they cannot be proved constant; the rest of the package (the gate) is scanned
	for _, ex := range []string{"internal/gen/", "internal/platform/migrate/", "internal/platform/testkit/", "internal/testkit/", "cmd/dq/",
		"internal/platform/partitions/create.go", "internal/platform/partitions/lock.go", "internal/platform/partitions/grants.go",
		"internal/platform/partitions/ddl.go", "internal/platform/partitions/heal.go", "internal/platform/partitions/rehome.go", "internal/platform/partitions/rehome_place.go",
		"internal/platform/partitions/drop.go", "internal/platform/partitions/drop_one.go", "internal/platform/partitions/drop_flip.go", "internal/platform/partitions/drop_log.go"} {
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
	r.wrappers(tw)
	for _, p := range tw.Pkgs {
		for i, f := range p.Files {
			r.files++
			r.scanFile(tw.Fset, p, f, p.Rels[i])
		}
	}
	return nil
}

func pgxMisuse(p *typedkit.Pkg, sel *ast.SelectorExpr) string {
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

// dirs lists the source directories a production run needs; strict runs fail when one is missing or unreadable.
func (r *run) need(rel string) (string, error) {
	dir := filepath.Join(r.root, rel)
	if _, err := os.Stat(dir); err != nil {
		if !r.strict && os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	return dir, nil
}

// sqlFiles scans .sql files below rel: migrations (Neon-only SQL) or sqlc request queries (request-path rules). Any other file in the
// query tree is unclassified and a finding.
func (r *run) sqlFiles(rel string, request bool) error {
	dir, err := r.need(rel)
	if err != nil || dir == "" {
		return err
	}
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rp, _ := filepath.Rel(r.root, p)
		rp = filepath.ToSlash(rp)
		if !strings.HasSuffix(p, ".sql") {
			if request && !strings.HasSuffix(p, ".gitkeep") && !strings.HasSuffix(p, ".md") {
				r.add(rp, 1, "unclassified file in the sqlc query tree (only .sql is scanned); move it or add a rule")
			}
			return nil
		}
		b, err := os.ReadFile(filepath.Clean(p)) //nolint:gosec // G122, G703: trusted local tree walked by a dev tool, no untrusted writer swaps paths
		if err != nil {
			return err
		}
		r.sql++
		if !request {
			for _, h := range migrationIssues(string(b)) {
				r.add(rp, h.line, h.msg)
			}
			return nil
		}
		is, ok := analyze(string(b))
		for _, m := range is {
			r.add(rp, m.line, m.msg)
		}
		if !ok {
			r.add(rp, 1, "query SQL cannot be tokenized; refusing to pass")
		}
		return nil
	})
}
