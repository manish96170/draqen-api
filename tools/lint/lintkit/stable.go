package lintkit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// Seen is the set of slash-relative paths a pass visited, including directories whose listing failed.
type Seen map[string]bool

// Walk is filepath.WalkDir that records every visited path in seen before calling fn. node_modules directories
// (deploy/cdk after npm ci) are third-party code and are skipped.
func Walk(root string, seen Seen, fn fs.WalkDirFunc) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && d.Name() == "node_modules" && p != root {
			return filepath.SkipDir
		}
		if rel, rerr := filepath.Rel(root, p); rerr == nil {
			seen[filepath.ToSlash(rel)] = true
		}
		return fn(p, d, err)
	})
}

// Stable runs a whole analysis. If a pass fails because a path vanished, its result is thrown away entirely and the analysis runs again
// from scratch; the second pass must complete and is then authoritative. It must also still see every path the first pass saw (except
// those ignore reports as transient): a source path that existed in pass one and is gone in pass two means the tree is changing under
// the lint, and that is an error, never a clean result. Any other error, or a second vanished path, is returned as is (exit 2).
func Stable[T any](what string, ignore func(rel string) bool, load func(seen Seen) (T, error)) (T, error) {
	seen1 := Seen{}
	v, err := load(seen1)
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return v, err
	}
	fmt.Fprintf(os.Stderr, "%s: tree changed while loading (%v); rerunning the whole analysis once\n", what, err)
	seen2 := Seen{}
	var zero T
	if v, err = load(seen2); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = fmt.Errorf("%s: tree still changing, refusing to pass: %w", what, err)
		}
		return zero, err
	}
	var lost []string
	for p := range seen1 {
		if !seen2[p] && (ignore == nil || !ignore(p)) {
			lost = append(lost, p)
		}
	}
	if len(lost) > 0 {
		sort.Strings(lost)
		return zero, fmt.Errorf("%s: path %s was present in the first pass and is gone in the rerun (%d paths), refusing to pass", what, lost[0], len(lost))
	}
	return v, nil
}

// IgnoreGenerated reports paths under internal/gen, which the lints never scan and generators may rewrite.
func IgnoreGenerated(rel string) bool {
	return len(rel) > len("internal/gen/") && rel[:len("internal/gen/")] == "internal/gen/"
}
