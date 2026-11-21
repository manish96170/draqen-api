package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	handlerLimit = 80
	defaultLimit = 150
	funcWarn     = 60
	funcFail     = 100
	dumpingFuncs = 3
)

// Violation is one finding in `file:line: rule: message` form.
type Violation struct {
	File, Rule, Msg string
	Line            int
	Warn            bool
}

func (v Violation) String() string {
	return fmt.Sprintf("%s:%d: %s: %s", v.File, v.Line, v.Rule, v.Msg)
}

func excluded(rel string) bool {
	rel = filepath.ToSlash(rel)
	switch {
	case strings.HasPrefix(rel, "internal/gen/"), strings.HasSuffix(rel, ".pb.go"):
		return true
	case strings.Contains(rel, "/testdata/"), strings.HasPrefix(rel, "testdata/"):
		return true
	case strings.Contains(rel, "/sqlc/"), strings.HasSuffix(rel, ".sql.go"):
		return true
	case strings.HasPrefix(rel, ".git/"), strings.HasPrefix(rel, "vendor/"):
		return true
	case strings.Contains(rel, "/node_modules/"):
		return true
	}
	return false
}

func collect(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			if rel != "." && excluded(rel+"/") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(p, ".go") && !excluded(rel) {
			files = append(files, rel)
		}
		return nil
	})
	return files, err
}

func limitFor(rel string) (int, string) {
	base := filepath.Base(rel)
	if strings.HasPrefix(base, "handler_") && !strings.HasSuffix(base, "_test.go") {
		return handlerLimit, "handler file"
	}
	return defaultLimit, "file"
}
