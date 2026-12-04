// Package catverify proves a merged catalogue YAML matches its Markdown sources.
package catverify

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
)

// Merged re-runs <catalog>/tools/merge.py on a copy of the catalogue and fails
// when the committed merged file differs from the fresh merge result.
func Merged(catalog, merged string) error {
	script := filepath.Join(catalog, "tools", "merge.py")
	if _, err := os.Stat(script); err != nil {
		return fmt.Errorf("cannot verify %s: %s not found (pass -no-verify to trust the merged file)", merged, script)
	}
	tmp, err := os.MkdirTemp("", "catverify")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	dst := filepath.Join(tmp, "docs", "catalogs")
	if err := copyTree(catalog, dst); err != nil {
		return err
	}
	cmd := exec.Command("python3", filepath.Join(dst, "tools", "merge.py")) //nolint:gosec // G204: fixed executable; arguments are test or tool inputs, never request data
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("catalogue merge failed: %w\n%s", err, out)
	}
	want, err := os.ReadFile(filepath.Clean(filepath.Join(dst, merged)))
	if err != nil {
		return err
	}
	have, err := os.ReadFile(filepath.Clean(filepath.Join(catalog, merged)))
	if err != nil {
		return err
	}
	if !bytes.Equal(want, have) {
		return fmt.Errorf("%s is stale against its Markdown sources; rerun catalogs/tools/merge.py", filepath.Join(catalog, merged))
	}
	return nil
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o750)
		}
		b, err := os.ReadFile(filepath.Clean(p)) //nolint:gosec // G122, G703: trusted local tree walked by a dev tool, no untrusted writer swaps paths
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o600) //nolint:gosec // G122, G703: trusted local tree walked by a dev tool, no untrusted writer swaps paths
	})
}
