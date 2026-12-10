// Command systemrolelint keeps the two-step claim pattern (F00 U60, role contract of U58) honest. Rules over non-test code of internal/ and cmd/:
//   - system-tenant-table: SQL text reachable from a function that runs as draqen_system (a TxOptions literal with System: true, or a call to a
//     same-package function that builds one) names a table that has ROW LEVEL SECURITY in db/migrations/**/*.sql and no grant to draqen_system.
//     Tenant data is read and written as draqen_app after the claim (db.Claim), never by the system role;
//   - role-switch: SET [LOCAL|SESSION] ROLE, RESET ROLE or SET SESSION AUTHORIZATION appear only in internal/platform/db.
//
// Limits: callees are followed by name inside the package (a method and a function of the same name are not told apart); a function that takes
// the system TxOptions as a parameter, or a wrapper that returns a ready transaction, is not seen as system code; package-level strings are
// resolved, strings built at run time are not. Usage: systemrolelint [-root DIR] [-allow FILE]. Output file:line: rule: message; exit 1 on findings.
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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

func inScope(rel string) bool {
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, "testdata/") || strings.HasPrefix(rel, "internal/gen/") {
		return false
	}
	return strings.HasPrefix(rel, "internal/") || strings.HasPrefix(rel, "cmd/")
}

func run(root, allowFile string) ([]finding, error) {
	allow, err := lintkit.LoadAllow(root, allowFile, "systemrolelint")
	if err != nil {
		return nil, err
	}
	if err := lintkit.CheckGrowth(root, "lint.allow", allow.Rows); err != nil {
		return nil, err
	}
	tenant, err := tenantTables(root)
	if err != nil {
		return nil, err
	}
	pkgs := map[string][]string{}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if !d.IsDir() && inScope(rel) {
			pkgs[filepath.Dir(rel)] = append(pkgs[filepath.Dir(rel)], rel)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var out []finding
	for _, files := range pkgs {
		fs, err := checkPackage(root, files, tenant)
		if err != nil {
			return nil, err
		}
		for _, f := range fs {
			if !allow.Match(f.File, f.Site, f.Rule) {
				out = append(out, f)
			}
		}
	}
	for _, r := range allow.StaleRows() {
		out = append(out, finding{File: r.Path, Rule: "stale-allow", Msg: "allow row hides no " + r.ID + " finding in " + r.Site + ": remove or shrink it"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out, nil
}

func main() {
	root := flag.String("root", ".", "repository root")
	allow := flag.String("allow", "tools/lint/lint.allow", "allow-list (relative to root)")
	flag.Parse()
	out, err := run(*root, *allow)
	if err != nil {
		fmt.Fprintln(os.Stderr, "systemrolelint:", err)
		os.Exit(2)
	}
	for _, f := range out {
		fmt.Println(f)
	}
	if len(out) > 0 {
		os.Exit(1)
	}
}
