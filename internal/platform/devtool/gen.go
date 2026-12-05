package devtool

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// generator is one tools/gen command and the file it owns.
type generator struct {
	name    string
	catalog bool   // takes -catalog
	out     string // default output, relative to the root
}

func generators() []generator {
	return []generator{
		{"eventcat", true, "internal/gen/eventcat/events_gen.go"},
		{"permcat", true, "internal/gen/permcat/atoms_gen.go"},
		{"registries", true, "internal/gen/registries_gen.go"},
		{"routes", false, "internal/gen/routes_gen.go"},
	}
}

// gen runs the generators of tools/gen. With --check nothing is written and every stale or missing file is reported (exit 1), so the CI
// contract job and `make check-gen` use the same command. --out-dir redirects the outputs (used by the drift tests).
func (e Env) gen(ctx context.Context, args []string) error {
	fs := e.flags("gen")
	check := fs.Bool("check", false, "fail when a generated file is missing or stale")
	cats := fs.String("catalogs", "catalogs-snapshot", "catalogue directory (CATALOGS in the Makefile)")
	outDir := fs.String("out-dir", "", "write or check the generated files in this directory instead of internal/gen")
	if err := parse(fs, args); err != nil {
		return err
	}
	var stale []string
	for _, g := range generators() {
		a := []string{"run", "./tools/gen/" + g.name}
		if g.catalog {
			a = append(a, "-catalog", *cats)
		}
		if *outDir != "" {
			a = append(a, "-out", filepath.Join(*outDir, filepath.Base(g.out)))
		}
		if *check {
			a = append(a, "-check")
		}
		if err := e.do(ctx, nil, "go", a...); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			stale = append(stale, g.name)
		}
	}
	if len(stale) > 0 {
		what := "failed"
		if *check {
			what = "is stale or missing, run dq gen"
		}
		return fmt.Errorf("generated output %s: %s", what, strings.Join(stale, ", "))
	}
	if *check {
		_, _ = fmt.Fprintln(e.Stdout, "dq gen --check: generated files are current")
	}
	return nil
}
