package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

// countCode returns the number of non-blank, non-comment-only lines.
func countCode(src string) int {
	n, inBlock := 0, false
	for _, line := range strings.Split(src, "\n") {
		t := strings.TrimSpace(line)
		if inBlock {
			i := strings.Index(t, "*/")
			if i < 0 {
				continue
			}
			inBlock, t = false, strings.TrimSpace(t[i+2:])
		}
		if strings.HasPrefix(t, "/*") {
			i := strings.Index(t, "*/")
			if i < 0 {
				inBlock = true
				continue
			}
			t = strings.TrimSpace(t[i+2:])
		}
		if t != "" && !strings.HasPrefix(t, "//") {
			n++
		}
	}
	return n
}

// excluded lists generated and fixture paths (F00 8.14).
func excluded(rel string) bool {
	switch {
	case strings.HasPrefix(rel, "internal/gen/"), strings.HasSuffix(rel, ".pb.go"), strings.HasSuffix(rel, ".sql.go"):
		return true
	case strings.Contains(rel, "/sqlc/"), strings.Contains(rel, "/testdata/"), strings.HasPrefix(rel, "testdata/"):
		return true
	}
	return strings.HasPrefix(rel, ".git/") || strings.HasPrefix(rel, "vendor/") || strings.Contains(rel, "/node_modules/")
}

func collect(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && excluded(rel+"/") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(rel, ".go") && !excluded(rel) {
			files = append(files, rel)
		}
		return nil
	})
	return files, err
}

// loadAllow reads rows `path | reason: ... | owner: ... | findings: N`; see lintkit.LoadAllow.
func loadAllow(root, file string) (lintkit.Allow, error) {
	if file == "" {
		return lintkit.Allow{Cap: map[string]int{}}, nil
	}
	return lintkit.LoadAllow(root, file, "")
}
