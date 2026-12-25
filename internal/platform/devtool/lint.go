package devtool

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// lints is the list of `make lint-platform`, in the same order. migrationlint is added last with -base.
func lints() [][]string {
	return [][]string{
		{"smallfiles"}, {"authzlint"}, {"visibilitylint", "-require-registry"}, {"rawsqllint"}, {"clocklint"},
		{"flaglint"}, {"tenantctxlint"}, {"cachekeylint"}, {"lockorderlint"}, {"neonlint"}, {"providerimports"}, {"systemrolelint"}, {"visibilitytestonly"},
	}
}

// lint runs every platform lint and reports all failures, not only the first. spectral runs when it is installed.
func (e Env) lint(ctx context.Context, args []string) error {
	fs := e.flags("lint")
	base := fs.String("base", "origin/main", "ref migrationlint compares merged migration files against")
	if err := e.parse(fs, args); err != nil {
		return err
	}
	var failed []string
	all := append(lints(), []string{"migrationlint", "-base", *base})
	for _, l := range all {
		if err := e.do(ctx, nil, "go", append([]string{"run", "./tools/lint/" + l[0]}, l[1:]...)...); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			failed = append(failed, l[0])
		}
	}
	if path, err := e.LookPath("spectral"); err == nil {
		files, _ := filepath.Glob(filepath.Join(e.Root, "contract", "*.yaml"))
		if err := e.do(ctx, nil, path, append([]string{"lint"}, files...)...); err != nil {
			failed = append(failed, "spectral")
		}
	} else {
		_, _ = fmt.Fprintln(e.Stderr, "dq lint: spectral not installed, skipped (CI runs it)")
	}
	if len(failed) > 0 {
		return fmt.Errorf("lint failed: %s", strings.Join(failed, ", "))
	}
	return nil
}
