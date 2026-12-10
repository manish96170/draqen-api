package devtool

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestUsageAndUnknown(t *testing.T) {
	env, _, errb := newEnv(t, &fakeRunner{})
	if c := Main(context.Background(), env, nil); c != ExitUsage {
		t.Fatalf("no args: %d", c)
	}
	if c := Main(context.Background(), env, []string{"nope"}); c != ExitUsage || !strings.Contains(errb.String(), "unknown command") {
		t.Fatalf("unknown: %d %s", c, errb.String())
	}
	if c := Main(context.Background(), env, []string{"gen", "extra"}); c != ExitUsage {
		t.Fatalf("extra arg: %d", c)
	}
	if c := Main(context.Background(), env, []string{"gen", "--bogus"}); c != ExitUsage {
		t.Fatalf("bad flag: %d", c)
	}
}

func TestGenRunsAllFourAndCheckFlag(t *testing.T) {
	r := &fakeRunner{}
	env, out, _ := newEnv(t, r)
	if c := Main(context.Background(), env, []string{"gen", "--check", "--catalogs", "cats"}); c != 0 {
		t.Fatalf("exit %d", c)
	}
	want := []string{"run ./tools/gen/eventcat -catalog cats -check", "run ./tools/gen/permcat -catalog cats -check",
		"run ./tools/gen/registries -catalog cats -check", "run ./tools/gen/routes -check"}
	got := r.lines()
	for i, w := range want {
		if i >= len(got) || got[i] != "go "+w {
			t.Fatalf("command %d: got %v want %q", i, got, w)
		}
	}
	if !strings.Contains(out.String(), "current") {
		t.Fatal(out.String())
	}
	r2 := &fakeRunner{}
	env2, _, _ := newEnv(t, r2)
	Main(context.Background(), env2, []string{"gen"})
	if hasLine(r2.lines(), "-check") || !hasLine(r2.lines(), "-catalog catalogs-snapshot") {
		t.Fatalf("plain gen: %v", r2.lines())
	}
}

func TestGenCheckReportsEveryStaleGenerator(t *testing.T) {
	r := &fakeRunner{fail: func(c Cmd) error {
		if strings.Contains(strings.Join(c.Args, " "), "permcat") || strings.Contains(strings.Join(c.Args, " "), "routes") {
			return errors.New("exit status 1")
		}
		return nil
	}}
	env, _, errb := newEnv(t, r)
	if c := Main(context.Background(), env, []string{"gen", "--check"}); c != ExitFail {
		t.Fatalf("exit %d", c)
	}
	if len(r.lines()) != 4 || !strings.Contains(errb.String(), "permcat, routes") || !strings.Contains(errb.String(), "stale") {
		t.Fatalf("%v %s", r.lines(), errb.String())
	}
}

func TestLintRunsAllAndReportsEveryFailure(t *testing.T) {
	r := &fakeRunner{fail: func(c Cmd) error {
		if hasLine([]string{strings.Join(c.Args, " ")}, "clocklint") || hasLine([]string{strings.Join(c.Args, " ")}, "migrationlint") {
			return errors.New("exit status 1")
		}
		return nil
	}}
	env, _, errb := newEnv(t, r)
	if c := Main(context.Background(), env, []string{"lint", "--base", "main"}); c != ExitFail {
		t.Fatalf("exit %d", c)
	}
	// The lint set grows with every lane that adds a lint, so the test asserts the required names (not a count) and that each line is a
	// well-formed `go run ./tools/lint/<name> ...` call; extra lints are allowed.
	required := []string{"smallfiles", "authzlint", "visibilitylint -require-registry", "rawsqllint", "clocklint", "flaglint", "tenantctxlint",
		"cachekeylint", "lockorderlint", "neonlint", "providerimports", "systemrolelint", "migrationlint -base main"}
	for _, line := range r.lines() {
		if !strings.HasPrefix(line, "go run ./tools/lint/") {
			t.Fatalf("malformed lint command %q in %v", line, r.lines())
		}
	}
	got := r.lines()
	for _, name := range required {
		if !hasLine(got, "go run ./tools/lint/"+name) {
			t.Fatalf("lint %q was not run: %v", name, got)
		}
	}
	if !strings.Contains(errb.String(), "clocklint, migrationlint") || !strings.Contains(errb.String(), "spectral not installed") {
		t.Fatal(errb.String())
	}
}

func TestSeedAndExplainAndMigrateArePluggable(t *testing.T) {
	env, _, errb := newEnv(t, &fakeRunner{})
	ctx := context.Background()
	if c := Main(ctx, env, []string{"seed", "--profile", "huge"}); c != ExitUsage {
		t.Fatalf("bad profile %d", c)
	}
	if c := Main(ctx, env, []string{"seed"}); c != ExitOpen || !strings.Contains(errb.String(), "F00-U27") {
		t.Fatalf("no seeder %d %s", c, errb.String())
	}
	var got SeedRequest
	env.Seed = func(_ context.Context, r SeedRequest) error { got = r; return nil }
	if c := Main(ctx, env, []string{"seed", "--profile", "small", "--seed", "7", "--workspace", "acme"}); c != 0 || got != (SeedRequest{"small", 7, "acme"}) {
		t.Fatalf("%d %+v", c, got)
	}
	if c := Main(ctx, env, []string{"explain-authz", "--user", "u"}); c != ExitUsage {
		t.Fatalf("missing flags %d", c)
	}
	args := []string{"explain-authz", "--user", "u", "--atom", "a.b", "--scope", "workspace"}
	if c := Main(ctx, env, args); c != ExitOpen {
		t.Fatalf("no engine %d", c)
	}
	prod, _, _ := newEnv(t, &fakeRunner{}, "STAGE", "prod")
	if c := Main(ctx, prod, args); c != ExitFail {
		t.Fatalf("prod %d", c)
	}
	if c := Main(ctx, env, []string{"migrate", "up"}); c != ExitOpen {
		t.Fatalf("migrate unwired %d", c)
	}
	var margs []string
	env.Migrate = func(_ context.Context, _ func(string) string, a []string) error { margs = a; return nil }
	if c := Main(ctx, env, []string{"migrate", "status", "-dir", "x"}); c != 0 || strings.Join(margs, " ") != "status -dir x" {
		t.Fatalf("%d %v", c, margs)
	}
}
