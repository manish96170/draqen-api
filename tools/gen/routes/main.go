// Command routes generates internal/gen/routes_gen.go from the contract fragments (F00-U04).
//
// Usage: go run ./tools/gen/routes [-in 'contract/*.yaml'] [-out internal/gen/routes_gen.go] [-prefix /v1] [-check]
// Exit code 1 on contract errors or, with -check, when the generated file is stale.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("routes", flag.ContinueOnError)
	in := fs.String("in", "contract/*.yaml", "comma separated contract file globs")
	out := fs.String("out", "internal/gen/routes_gen.go", "generated file")
	prefix := fs.String("prefix", "/v1", "path prefix when a file has no relative servers url")
	check := fs.Bool("check", false, "fail when the generated file is out of date")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	files, err := expand(*in)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "routes:", err)
		return 2
	}
	p := &Problems{}
	entries := Load(files, *prefix, p)
	p.sorted()
	for _, w := range p.Warnings {
		_, _ = fmt.Fprintln(stderr, "warning:", w)
	}
	for _, e := range p.Errors {
		_, _ = fmt.Fprintln(stderr, "error:", e)
	}
	if len(p.Errors) > 0 {
		return 1
	}
	src, err := Emit(entries)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "routes: format:", err)
		return 2
	}
	_, _ = fmt.Fprintf(stdout, "routes: %d operations from %d files, %d warnings\n", len(entries), len(files), len(p.Warnings))
	if *check {
		cur, _ := os.ReadFile(*out)
		if !bytes.Equal(cur, src) {
			_, _ = fmt.Fprintf(stderr, "routes: %s is stale, run go run ./tools/gen/routes\n", *out)
			return 1
		}
		return 0
	}
	if err := os.WriteFile(*out, src, 0o600); err != nil {
		_, _ = fmt.Fprintln(stderr, "routes:", err)
		return 2
	}
	return 0
}
