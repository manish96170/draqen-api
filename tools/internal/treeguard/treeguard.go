// Package treeguard lets a package's TestMain fail the run when its tests create or delete files in the source tree. Tests that need
// scratch space must use t.TempDir(); a stray directory under internal/ is seen by every lint that walks the repository in parallel.
package treeguard

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

var skip = map[string]bool{".git": true, "node_modules": true, "bin": true, "dist": true, "cdk.out": true}

// Snapshot lists every path under root (slash-relative, directories included) except the VCS and build-output directories that sit
// directly at the root; a bin or dist directory nested inside source is still tracked.
func Snapshot(root string) (map[string]bool, error) {
	out := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() && rel == d.Name() && skip[rel] {
			return filepath.SkipDir
		}
		out[filepath.ToSlash(rel)] = true
		return nil
	})
	return out, err
}

// Diff returns the sorted paths added ("+ p") or removed ("- p") between two snapshots.
func Diff(before, after map[string]bool) []string {
	var d []string
	for p := range after {
		if !before[p] {
			d = append(d, "+ "+p)
		}
	}
	for p := range before {
		if !after[p] {
			d = append(d, "- "+p)
		}
	}
	sort.Strings(d)
	return d
}

// Main runs the package's tests and exits 1 if they changed the file set under root. Use it from TestMain: treeguard.Main(m, "../../..").
func Main(m *testing.M, root string) {
	before, err := Snapshot(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "treeguard: snapshot:", err)
		os.Exit(2)
	}
	code := m.Run()
	after, err := Snapshot(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "treeguard: snapshot:", err)
		os.Exit(2)
	}
	if d := Diff(before, after); len(d) > 0 {
		fmt.Fprintf(os.Stderr, "treeguard: tests changed the source tree (use t.TempDir):\n%v\n", d)
		code = 1
	}
	os.Exit(code)
}
