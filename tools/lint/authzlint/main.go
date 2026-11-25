// Command authzlint checks that code reaches authorization only through the authz.Authorizer facade
// (ADR-008, F00 2.2 platform/authz). Rules over non-test code of internal/ (internal/platform/authz excluded):
//   - decision-forge: no authz.Decision literal with Allow: true outside internal/platform/testkit;
//   - atom-const: the atom argument of Can, Require, Plan and Explain is a constant (literal, constant
//     identifier or selector), never a call, concatenation or fmt.Sprintf, so every atom is greppable;
//   - result-dropped: Require is never a bare statement or assigned to _, Can never has its Decision assigned to _;
//   - handler-no-authz: a handler_*.go holds an authz.Require or authz.Can call or `//authz:public <reason>` (F00 2.2 router).
//
// Usage: authzlint [-root DIR] [-allow FILE]. Output file:line: rule: message; exit 1 on findings.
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
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, "testdata/") {
		return false
	}
	return strings.HasPrefix(rel, "internal/") && !strings.HasPrefix(rel, "internal/platform/authz/") && !strings.HasPrefix(rel, "internal/gen/")
}

func run(root, allowFile string) ([]finding, error) {
	allow, err := lintkit.LoadAllow(root, allowFile, "authzlint")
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
