package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func git(repo string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).Output() //nolint:gosec // G204: fixed executable; arguments are test or tool inputs, never request data
	return strings.TrimSpace(string(out)), err
}

func syncSnapshot(docs string) error {
	if docs == "" {
		return fmt.Errorf("-docs is required (the docs repo checkout)")
	}
	src := filepath.Join(docs, "docs", "catalogs")
	if _, err := os.Stat(filepath.Join(src, "tools", "merge.py")); err != nil {
		return fmt.Errorf("%s is not the docs catalogue directory: %w", src, err)
	}
	commit, err := git(docs, "rev-parse", "HEAD")
	if err != nil {
		return fmt.Errorf("docs checkout is not a git repository: %w", err)
	}
	if dirty, _ := git(docs, "status", "--porcelain", "--", "docs/catalogs"); dirty != "" {
		return fmt.Errorf("docs/catalogs has uncommitted changes; the snapshot must match docs commit %s", commit)
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dir, rel), 0o750)
		}
		if skip(filepath.ToSlash(rel)) {
			return nil
		}
		b, err := os.ReadFile(filepath.Clean(p)) //nolint:gosec // G122, G703: trusted local tree walked by a dev tool, no untrusted writer swaps paths
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, rel), b, 0o600) //nolint:gosec // G122, G703: trusted local tree walked by a dev tool, no untrusted writer swaps paths
	})
	if err != nil {
		return err
	}
	files, err := hashTree(dir)
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(manifest{DocsCommit: commit, Source: "docs/catalogs of the private docs repository", Files: files}, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, manifestName), append(b, '\n'), 0o600); err != nil {
		return err
	}
	fmt.Printf("catalogs-snapshot: %d files from docs commit %s\n", len(files), commit)
	return nil
}
