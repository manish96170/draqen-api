// Package lintkit holds the exception-list and import-resolution helpers shared by the CI lints.
package lintkit

import (
	"bufio"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// Lints are the names a row of lint.allow may carry in its first column.
var Lints = map[string]bool{"authzlint": true, "rawsqllint": true, "clocklint": true, "flaglint": true, "visibilitylint": true}

// Allow is a parsed exception list. Cap maps a path of this lint to the number of findings it may hide.
type Allow struct {
	Cap  map[string]int
	Rows int
}

// Covers reports whether n findings in rel are all within an approved exception.
func (a Allow) Covers(rel string, n int) bool {
	c, ok := a.Cap[rel]
	return ok && n <= c
}

// LoadAllow reads rows `[lint |] path | reason: ... | owner: ... | findings: N`. lint is "" for smallfiles.allow.
// A malformed row, an empty reason or owner, a duplicate, a missing path or an unknown lint is an error.
// A missing file is an empty list.
func LoadAllow(root, file, lint string) (Allow, error) {
	a := Allow{Cap: map[string]int{}}
	f, err := os.Open(filepath.Join(root, file))
	if os.IsNotExist(err) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	defer f.Close()
	seen := map[string]bool{}
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		owner, rel, limit, err := parseRow(strings.Split(line, "|"), lint != "")
		if err != nil {
			return a, fmt.Errorf("%s:%d: %w", file, n, err)
		}
		if owner != "" && !Lints[owner] {
			return a, fmt.Errorf("%s:%d: unknown lint %q", file, n, owner)
		}
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			return a, fmt.Errorf("%s:%d: path %s does not exist", file, n, rel)
		}
		key := owner + "|" + rel
		if seen[key] {
			return a, fmt.Errorf("%s:%d: duplicate row for %s", file, n, rel)
		}
		seen[key] = true
		a.Rows++
		if owner == lint {
			a.Cap[rel] = limit
		}
	}
	return a, sc.Err()
}

func parseRow(p []string, withLint bool) (lint, rel string, limit int, err error) {
	for i := range p {
		p[i] = strings.TrimSpace(p[i])
	}
	if withLint {
		if len(p) < 1 {
			return "", "", 0, fmt.Errorf("row needs a lint column")
		}
		lint, p = p[0], p[1:]
	}
	if len(p) != 4 || p[0] == "" || path.IsAbs(p[0]) || strings.Contains(p[0], "..") {
		return "", "", 0, fmt.Errorf("row must be `%spath | reason: ... | owner: ... | findings: N`", map[bool]string{true: "lint | ", false: ""}[withLint])
	}
	vals := map[string]string{}
	for _, kv := range p[1:] {
		k, v, ok := strings.Cut(kv, ":")
		v = strings.TrimSpace(v)
		if !ok || v == "" || vals[k] != "" || (k != "reason" && k != "owner" && k != "findings") {
			return "", "", 0, fmt.Errorf("field %q must be reason:, owner: or findings: with a value", kv)
		}
		vals[k] = v
	}
	limit, err = strconv.Atoi(vals["findings"])
	if err != nil || limit < 1 || vals["reason"] == "" || vals["owner"] == "" {
		return "", "", 0, fmt.Errorf("row needs a non-empty reason, owner and a positive findings count")
	}
	return lint, p[0], limit, nil
}

// CheckGrowth fails when the list holds more rows than the approved baseline in tools/lint/allow.baseline
// (lines `<list> <rows>`). A list without a baseline entry may hold no rows.
func CheckGrowth(root, list string, rows int) error {
	data, _ := os.ReadFile(filepath.Join(root, "tools/lint/allow.baseline"))
	base := 0
	for _, l := range strings.Split(string(data), "\n") {
		if f := strings.Fields(l); len(f) == 2 && f[0] == list {
			base, _ = strconv.Atoi(f[1])
		}
	}
	if rows > base {
		return fmt.Errorf("%s has %d rows, approved baseline is %d (tools/lint/allow.baseline); the list must shrink", list, rows, base)
	}
	return nil
}
