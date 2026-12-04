package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// loadAllow reads rows `path | reason: ... | owner: ...`. Rows without a reason are rejected.
func loadAllow(root, path string) (map[string]bool, error) {
	allow := map[string]bool{}
	f, err := os.Open(filepath.Clean(filepath.Join(root, path)))
	if os.IsNotExist(err) {
		return allow, nil
	}
	if err != nil {
		return nil, err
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
			return nil, fmt.Errorf("%s:%d: row must be `path | reason: ... | owner: ...`", path, n)
		}
		allow[filepath.ToSlash(strings.TrimSpace(parts[0]))] = true
	}
	return allow, sc.Err()
}
