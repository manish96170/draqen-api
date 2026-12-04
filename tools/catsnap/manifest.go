package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const manifestName = "MANIFEST.json"

type manifest struct {
	DocsCommit string            `json:"docs_commit"`
	Source     string            `json:"source"`
	Files      map[string]string `json:"files"`
}

func skip(rel string) bool {
	return rel == manifestName || strings.Contains(rel, "__pycache__") || strings.HasSuffix(rel, ".DS_Store") || strings.HasSuffix(rel, ".pyc")
}

func hashTree(root string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if skip(rel) {
			return nil
		}
		b, err := os.ReadFile(filepath.Clean(p)) //nolint:gosec // G122, G703: trusted local tree walked by a dev tool, no untrusted writer swaps paths
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out[rel] = hex.EncodeToString(sum[:])
		return nil
	})
	return out, err
}

func check() error {
	raw, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		return fmt.Errorf("%s: %w (run make catalog-sync)", manifestName, err)
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("%s: %w", manifestName, err)
	}
	have, err := hashTree(dir)
	if err != nil {
		return err
	}
	var bad []string
	for f, h := range m.Files {
		switch got, ok := have[f]; {
		case !ok:
			bad = append(bad, "missing: "+f)
		case got != h:
			bad = append(bad, "changed: "+f)
		}
	}
	for f := range have {
		if _, ok := m.Files[f]; !ok {
			bad = append(bad, "not in manifest: "+f)
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return fmt.Errorf("%s disagrees with %s (edit via make catalog-sync only):\n  %s", dir, manifestName, strings.Join(bad, "\n  "))
	}
	fmt.Printf("catalogs-snapshot: %d files match the manifest (docs commit %s)\n", len(have), m.DocsCommit)
	return nil
}
