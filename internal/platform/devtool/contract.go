package devtool

import (
	"context"
	"fmt"
)

const contractUsage = "usage: dq contract merge [--check] [--dir contract] [--out-dir contract/out]"

// contract runs the merge tool of tools/contract. `merge` writes openapi.yaml, openapi.public.yaml, openapi.json and operations.json
// into --out-dir (generated, never committed, F28 RULE-1). `merge --check` merges twice in memory, writes nothing and fails on any
// problem or on output that differs between the two runs, so CI and a pre-commit hook can run it.
func (e Env) contract(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] != "merge" {
		return fmt.Errorf("%w: %s", ErrUsage, contractUsage)
	}
	fs := e.flags("contract merge")
	check := fs.Bool("check", false, "merge twice in memory, compare, write nothing")
	dir := fs.String("dir", "contract", "directory with the fragments")
	out := fs.String("out-dir", "contract/out", "directory for the generated files")
	if err := e.parse(fs, args[1:]); err != nil {
		return err
	}
	a := []string{"run", "./tools/contract", "-dir", *dir, "-out", *out}
	if *check {
		a = append(a, "-check")
	}
	if err := e.do(ctx, goEnv(), "go", a...); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("contract merge failed")
	}
	return nil
}
