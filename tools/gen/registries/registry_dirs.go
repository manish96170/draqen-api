package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// registryDirs requires a readable root/internal and returns every internal/<module>/registry directory.
func registryDirs(root string) ([]string, error) {
	internal := filepath.Join(root, "internal")
	mods, err := os.ReadDir(internal)
	if err != nil {
		return nil, fmt.Errorf("registry root: %w", err)
	}
	var dirs []string
	for _, m := range mods {
		dir := filepath.Join(internal, m.Name(), "registry")
		fi, err := os.Stat(dir)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return nil, fmt.Errorf("registry root: %w", err)
		case fi.IsDir():
			dirs = append(dirs, dir)
		}
	}
	sort.Strings(dirs)
	return dirs, nil
}
