package main

import (
	"fmt"
	"os"
	"runtime/debug"
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

func inScope(rel string) bool {
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, "testdata/") {
		return false
	}
	return (strings.HasPrefix(rel, "internal/") || strings.HasPrefix(rel, "cmd/")) && !strings.HasPrefix(rel, "internal/gen/")
}

func run(root string) (out []finding, err error) {
	defer func() {
		if r := recover(); r != nil {
			if os.Getenv("LINT_TRACE") != "" {
				fmt.Fprintln(os.Stderr, string(debug.Stack()))
			}
			out, err = nil, fmt.Errorf("internal error, refusing to pass: %v", r)
		}
	}()
	tw, err := typedkit.Load(root, inScope)
	if err != nil {
		return nil, err
	}
	if err := typedkit.ComputeStartup(tw).Check(); err != nil {
		return nil, err
	}
	w := newWorld(tw, root)
	w.index()
	w.aliases()
	w.tierAliases()
	w.scanWrites()
	w.varFindings()
	w.tierFindings()
	seen := map[string]bool{}
	for _, f := range w.out {
		if !seen[f.String()] {
			seen[f.String()] = true
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out, nil
}
