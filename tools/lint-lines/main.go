// Command lint-lines enforces the small-files rule (ADR-011 section 3, F00 8.14).
//
// Usage: lint-lines [-root DIR] [-allow FILE]
// Output: file:line: rule: message. Exit code 1 when violations exist.
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
)

func main() {
	root := flag.String("root", ".", "repository root")
	allowPath := flag.String("allow", "tools/lint-lines/allow.txt", "allow-list file (relative to root)")
	flag.Parse()

	allow, err := loadAllow(*root, *allowPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "lint-lines:", err)
		os.Exit(2)
	}
	files, err := collect(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "lint-lines:", err)
		os.Exit(2)
	}
	var out []Violation
	for _, f := range files {
		out = append(out, checkFile(*root, f, allow)...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	failed := false
	for _, v := range out {
		fmt.Println(v)
		if !v.Warn {
			failed = true
		}
	}
	fmt.Printf("lint-lines: %d files, %d findings, %d allow-listed paths\n", len(files), len(out), len(allow))
	if failed {
		os.Exit(1)
	}
}
