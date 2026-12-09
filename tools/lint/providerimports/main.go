// Command providerimports enforces portability.md 7.4 (F27 I59): provider SDKs (aws, gcp, oci, azure, minio), the API Gateway v2
// Lambda event types and provider environment variables may appear only in the packages named in allow.txt (the adapters).
// Non-test and test files are both checked; a test file needs the same allow entry as its package.
// An allow.txt entry that covers no finding fails the run, so the list cannot rot.
//
// Usage: providerimports [-root DIR] [-allow FILE]. Output file:line: providerimports: rule: message; exit 1 on findings, 2 on an error.
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

func scanned(rel string, d fs.DirEntry) bool {
	if d.IsDir() {
		return false
	}
	return strings.HasSuffix(rel, ".go") && !strings.HasPrefix(rel, ".git/") && !strings.HasPrefix(rel, "testdata/") && !strings.Contains(rel, "/testdata/")
}

func run(root, allowFile string, now time.Time) ([]finding, error) {
	allow, err := loadAllow(root, allowFile, now)
	if err != nil {
		return nil, err
	}
	var out []finding
	err = lintkit.Walk(root, lintkit.Seen{}, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() && (rel == ".git" || d.Name() == "testdata") {
			return filepath.SkipDir
		}
		if !scanned(rel, d) {
			return nil
		}
		fs, err := scan(rel, root)
		for _, f := range fs {
			if !allow.permit(rel, f.Key) {
				out = append(out, f)
			}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	out = append(out, allow.unused(allowFile)...)
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Line < b.Line || (a.Line == b.Line && a.Rule < b.Rule)
	})
	return out, nil
}

func main() {
	root := flag.String("root", ".", "repository root")
	allow := flag.String("allow", "tools/lint/providerimports/allow.txt", "allow list (relative to root)")
	flag.Parse()
	out, err := run(*root, *allow, clock.System().Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, "providerimports:", err)
		os.Exit(2)
	}
	for _, l := range out {
		fmt.Println(l)
	}
	if len(out) > 0 {
		os.Exit(1)
	}
}
