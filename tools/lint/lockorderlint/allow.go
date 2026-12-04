package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const allowFile = "tools/lint/lockorderlint/unanalysed.allow"

// acknowledge turns every unanalysed item into a finding unless the allow file lists it with a reason. An entry without a reason, or
// one that matches nothing, is itself a finding: the list cannot rot. Format: kind TAB name TAB reason (kind is package, file or function; a trailing ? on the kind marks an entry that may match nothing, such as generated code that is absent from a bare checkout).
func acknowledge(root string, out []finding, un []unan) ([]finding, []unan, int, error) {
	allowed, optional := map[unan]bool{}, map[unan]bool{}
	used := map[unan]bool{}
	if b, err := os.ReadFile(filepath.Clean(filepath.Join(root, allowFile))); err == nil {
		for i, line := range strings.Split(string(b), "\n") {
			if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			f := strings.SplitN(line, "\t", 3)
			if len(f) != 3 || strings.TrimSpace(f[2]) == "" {
				return nil, nil, 0, fmt.Errorf("%s:%d: an entry needs kind, name and a reason, separated by tabs", allowFile, i+1)
			}
			id := unan{Kind: strings.TrimSuffix(f[0], "?"), Name: f[1]}
			allowed[id], optional[id] = true, strings.HasSuffix(f[0], "?")
		}
	}
	var ack []unan
	count := 0
	seen := map[unan]bool{}
	sort.Slice(un, func(i, j int) bool { return un[i].Kind+un[i].Name+un[i].Why < un[j].Kind+un[j].Name+un[j].Why })
	for _, u := range un {
		id := unan{Kind: u.Kind, Name: u.Name}
		if seen[u] {
			continue
		}
		seen[u] = true
		count++
		if allowed[id] {
			used[id], ack = true, append(ack, u)
			continue
		}
		file := u.Name
		if u.Kind == "function" {
			file = "(function)"
		}
		out = append(out, finding{file, 0, "unanalysed", u.Kind + " " + u.Name + " was not analysed: " + u.Why})
	}
	for id := range allowed {
		if !used[id] && !optional[id] {
			out = append(out, finding{allowFile, 0, "unanalysed-allow", "stale entry " + id.Kind + " " + id.Name + " matches nothing: remove it"})
		}
	}
	return out, ack, count, nil
}
