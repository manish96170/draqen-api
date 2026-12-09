package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

// loadAllow reads rows `path | reason: ... | owner: ...`. Rows without a reason are rejected.
func loadAllow(root, path string) (map[string]bool, error) {
	allow := map[string]bool{}
	for _, part := range lintkit.AllowParts(root, path) {
		if err := loadAllowFile(allow, root, part); err != nil {
			return nil, err
		}
	}
	return allow, nil
}

func loadAllowFile(allow map[string]bool, root, path string) error {
	f, err := os.Open(filepath.Clean(filepath.Join(root, path)))
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 3 || !strings.Contains(parts[1], "reason:") || !strings.Contains(parts[2], "owner:") {
			return fmt.Errorf("%s:%d: row must be `path | reason: ... | owner: ...`", path, n)
		}
		allow[filepath.ToSlash(strings.TrimSpace(parts[0]))] = true
	}
	return sc.Err()
}
