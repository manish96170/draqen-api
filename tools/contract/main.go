// Command contract merges contract/*.yaml into openapi.yaml, openapi.public.yaml, openapi.json and operations.json (F28-U01).
//
// Usage: go run ./tools/contract [-dir contract] [-out contract/out] [-check]
//
// -check merges twice in memory, requires identical bytes and writes nothing. Exit 1 on any problem, 2 on a usage error.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/manish96170/draqen-api/tools/contract/merge"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("contract", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", "contract", "directory with the fragments")
	out := fs.String("out", filepath.Join("contract", "out"), "directory for the generated files (never committed)")
	check := fs.Bool("check", false, "merge twice, compare, write nothing")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	files, err := merge.Render(*dir)
	if err != nil {
		report(stderr, err)
		return 1
	}
	if *check {
		again, err := merge.Render(*dir)
		if err != nil || !same(files, again) {
			_, _ = fmt.Fprintln(stderr, "contract merge: the output is not deterministic")
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "contract merge --check: ok (%d files, deterministic)\n", len(files))
		return 0
	}
	if err := os.MkdirAll(*out, 0o750); err != nil {
		_, _ = fmt.Fprintln(stderr, "contract merge:", err)
		return 1
	}
	for _, name := range sortedNames(files) {
		if err := os.WriteFile(filepath.Join(*out, name), files[name], 0o600); err != nil {
			_, _ = fmt.Fprintln(stderr, "contract merge:", err)
			return 1
		}
		_, _ = fmt.Fprintln(stdout, "wrote", filepath.Join(*out, name))
	}
	return 0
}

func report(w io.Writer, err error) {
	if ps, ok := err.(merge.Problems); ok {
		for _, p := range ps {
			_, _ = fmt.Fprintln(w, p)
		}
		return
	}
	_, _ = fmt.Fprintln(w, "contract merge:", err)
}

func same(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if !bytes.Equal(v, b[k]) {
			return false
		}
	}
	return true
}

func sortedNames(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
