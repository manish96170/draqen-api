package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

// loadAllow reads rows `path | reason: ... | owner: ...`; a row without reason or owner is an error.
func loadAllow(file string) (map[string]bool, error) {
	allow := map[string]bool{}
	f, err := os.Open(file)
	if os.IsNotExist(err) {
		return allow, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p := strings.Split(line, "|")
		if len(p) < 3 || !strings.Contains(p[1], "reason:") || !strings.Contains(p[2], "owner:") {
			return nil, fmt.Errorf("%s:%d: row must be `path | reason: ... | owner: ...`", file, n)
		}
		allow[strings.TrimSpace(p[0])] = true
	}
	return allow, sc.Err()
}
