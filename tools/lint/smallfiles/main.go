// Command smallfiles enforces the small-files rule (F00 8.14, ADR-011 section 3).
//
// Usage: smallfiles [-root DIR] [-allow FILE] [-baseline N]. Output: file:line: rule: message.
// Exit 1 on failures (warnings do not fail). -baseline N overrides the approved list size of tools/lint/allow.baseline;
// the run prints the delta and fails when the list grew.
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

func main() {
	root := flag.String("root", ".", "repository root")
	allowFile := flag.String("allow", "tools/lint/smallfiles.allow", "allow-list (relative to root)")
	baseline := flag.Int("baseline", -1, "allow-list rows at the previous release (-1 skips the growth check)")
	flag.Parse()
	allow, err := loadAllow(*root, *allowFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "smallfiles:", err)
		os.Exit(2)
	}
	files, err := collect(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "smallfiles:", err)
		os.Exit(2)
	}
	var out []Violation
	for _, f := range files {
		out = append(out, checkFile(*root, f, allow)...)
	}
	for _, rel := range allow.Stale() {
		out = append(out, Violation{File: rel, Line: 1, Rule: "stale-allow", Msg: "allow row hides no finding: remove it"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	failed := false
	for _, v := range out {
		fmt.Println(v)
		failed = failed || !v.Warn
	}
	fmt.Printf("smallfiles: %d files, %d findings, %d allow-listed paths\n", len(files), len(out), allow.Rows)
	if *baseline >= 0 {
		fmt.Printf("smallfiles: allow-list delta %+d against baseline %d\n", allow.Rows-*baseline, *baseline)
		failed = failed || allow.Rows > *baseline
	} else if err := lintkit.CheckGrowth(*root, "smallfiles.allow", allow.Rows); err != nil {
		fmt.Fprintln(os.Stderr, "smallfiles:", err)
		failed = true
	}
	if failed {
		os.Exit(1)
	}
}
