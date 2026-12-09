package main

import (
	"bufio"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

// entry is one line of allow.txt: files under Pkg (a slash path; a segment may hold * or ?) may trigger findings whose key starts with an item.
type entry struct {
	File string
	Line int
	Pkg  string
	Seg  []string
	Used map[string]bool // item -> some finding was covered by it
}

func (e *entry) covers(rel string) bool {
	segs := strings.Split(rel, "/")
	if len(segs) < len(e.Seg) {
		return false
	}
	for i, p := range e.Seg {
		if ok, _ := path.Match(p, segs[i]); !ok {
			return false
		}
	}
	return true
}

type allowList []*entry

// permit reports whether a finding of file rel is covered, and marks the covering item as used.
func (a allowList) permit(rel, key string) bool {
	for _, e := range a {
		if !e.covers(rel) {
			continue
		}
		for item := range e.Used {
			if strings.HasPrefix(key, item) {
				e.Used[item] = true
				return true
			}
		}
	}
	return false
}

// unused lists the allow.txt lines (and items) that covered nothing in the run, so the list cannot rot.
func (a allowList) unused(file string) []finding {
	var out []finding
	for _, e := range a {
		for item, used := range e.Used {
			if !used {
				out = append(out, finding{File: first(e.File, file), Line: e.Line, Rule: "allow", Msg: fmt.Sprintf("unused allow entry %s -> %s covers no finding; remove it", e.Pkg, item)})
			}
		}
	}
	return out
}

// loadAllow reads `pkg -> item[, item] | reason: ... | owner: ... [| expires: YYYY-MM-DD]`; blank lines and # comments are skipped.
// Reason and owner are mandatory, an item must start with a forbidden key (an item such as `github.com/` is too broad), a package
// may appear once, and an expired row is an error. A missing file is an error: the list is part of the lint.
func loadAllow(root, file string, now time.Time) (allowList, error) {
	if _, err := os.Stat(filepath.Join(root, file)); err != nil {
		return nil, err
	}
	var a allowList
	seen := map[string]bool{}
	for _, part := range lintkit.AllowParts(root, file) {
		if err := loadAllowFile(&a, seen, root, part, now); err != nil {
			return nil, err
		}
	}
	return a, nil
}

func loadAllowFile(a *allowList, seen map[string]bool, root, file string, now time.Time) error {
	f, err := os.Open(filepath.Clean(filepath.Join(root, file)))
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
		e, err := parseEntry(line, n, now)
		if err != nil {
			return fmt.Errorf("%s:%d: %w", file, n, err)
		}
		e.File = file
		if seen[e.Pkg] {
			return fmt.Errorf("%s:%d: duplicate entry for %s", file, n, e.Pkg)
		}
		seen[e.Pkg] = true
		*a = append(*a, e)
	}
	return sc.Err()
}

func parseEntry(line string, n int, now time.Time) (*entry, error) {
	parts := strings.Split(line, "|")
	pkg, items, ok := strings.Cut(parts[0], "->")
	pkg = strings.Trim(strings.TrimSpace(pkg), "/")
	if !ok || pkg == "" || strings.Contains(pkg, "..") {
		return nil, fmt.Errorf("want `package-prefix -> allowed-prefix[, ...] | reason: ... | owner: ...`")
	}
	e := &entry{Line: n, Pkg: pkg, Seg: strings.Split(pkg, "/"), Used: map[string]bool{}}
	for _, it := range strings.Split(items, ",") {
		it = strings.TrimSpace(it)
		if _, bad := byKey(it); !bad || it == "" {
			return nil, fmt.Errorf("allowed prefix %q must start with a forbidden prefix of rules.go (too broad or not a provider)", it)
		}
		e.Used[it] = false
	}
	fields := map[string]string{}
	for _, p := range parts[1:] {
		k, v, _ := strings.Cut(strings.TrimSpace(p), ":")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if _, dup := fields[k]; dup || v == "" || (k != "reason" && k != "owner" && k != "expires") {
			return nil, fmt.Errorf("bad or duplicate field %q", k)
		}
		fields[k] = v
	}
	if fields["reason"] == "" || fields["owner"] == "" {
		return nil, fmt.Errorf("reason and owner are mandatory")
	}
	if d, has := fields["expires"]; has {
		over, err := lintkit.Expired(d, now)
		if err != nil || over {
			return nil, fmt.Errorf("expires %q: not YYYY-MM-DD or already past", d)
		}
	}
	return e, nil
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
