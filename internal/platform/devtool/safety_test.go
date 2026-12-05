package devtool

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func run(env Env, args ...string) int { return Main(context.Background(), env, args) }

func TestFlociUsesItsOwnProjectAndKeepsVolumesUnlessAsked(t *testing.T) {
	r := &fakeRunner{}
	env, _, _ := newEnv(t, r, "STAGE", "dev")
	if c := run(env, "up", "--down"); c != 0 {
		t.Fatalf("exit %d", c)
	}
	if c := run(env, "up", "--down", "--volumes"); c != 0 {
		t.Fatalf("exit %d", c)
	}
	got := r.lines()
	if got[0] != "docker compose -p "+env.flociProject()+" -f deploy/compose/dev.yml --profile floci down" {
		t.Fatalf("%v", got)
	}
	if got[1] != got[0]+" -v" {
		t.Fatalf("%v", got)
	}
	r2 := &fakeRunner{}
	env2, _, _ := newEnv(t, r2, "FLOCI_PORT", "1")
	run(env2, "up", "--timeout", "1ms")
	if !hasLine(r2.lines(), "-p "+env2.flociProject()+" -f deploy/compose/dev.yml --profile floci up -d floci") || hasLine(r2.lines(), "-p "+env2.project()+" ") {
		t.Fatalf("%v", r2.lines())
	}
}

func TestDestructiveCommandsRefuseOutsideDevLocalTest(t *testing.T) {
	for _, stage := range []string{"production", "prod", "staging", "Dev"} {
		r := &fakeRunner{}
		env, _, errb := newEnv(t, r, "STAGE", stage)
		env.Seed = func(context.Context, SeedRequest) error { t.Error("seed ran"); return nil }
		env.Explain = func(context.Context, ExplainRequest) error { t.Error("explain ran"); return nil }
		env.Migrate = migrateRecorder(new([]string))
		for _, args := range [][]string{{"up", "--down"}, {"up", "--down", "--volumes"}, {"dev", "--reset", "--stub"}, {"seed"},
			{"explain-authz", "--user", "u", "--atom", "a", "--scope", "s"}} {
			if c := run(env, args...); c != ExitFail || !strings.Contains(errb.String(), "refused: STAGE="+stage) {
				t.Errorf("STAGE=%s %v: exit %d %s", stage, args, c, errb.String())
			}
		}
		if len(r.lines()) != 0 {
			t.Errorf("STAGE=%s ran %v", stage, r.lines())
		}
	}
	for _, stage := range []string{"", "dev", "local", "test"} {
		env, _, _ := newEnv(t, &fakeRunner{}, "STAGE", stage)
		if c := run(env, "up", "--down"); c != 0 {
			t.Errorf("STAGE=%q refused", stage)
		}
	}
}

func TestResetRemovesOnlyTheDevProjectVolumes(t *testing.T) {
	r := &fakeRunner{}
	env, _, _ := newEnv(t, r, "HTTP_ADDR", freeAddr(t))
	env.Migrate = migrateRecorder(new([]string))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	Main(ctx, env, []string{"dev", "--reset", "--stub", "--no-seed"})
	if r.lines()[0] != "docker compose -p "+env.project()+" -f deploy/compose/dev.yml down -v" {
		t.Fatalf("%v", r.lines())
	}
}

func TestHelpPrintsUsageAndSucceeds(t *testing.T) {
	for _, c := range []string{"gen", "lint", "dev", "up", "seed", "explain-authz", "migrate"} {
		env, out, _ := newEnv(t, &fakeRunner{})
		if code := run(env, c, "--help"); code != 0 || !strings.Contains(out.String(), "dq") {
			t.Errorf("%s --help: %d %q", c, code, out.String())
		}
		env2, _, _ := newEnv(t, &fakeRunner{})
		if c == "migrate" {
			continue
		}
		if code := run(env2, c, "--no-such-flag"); code != ExitUsage {
			t.Errorf("%s bad flag: %d", c, code)
		}
	}
}

func TestDevServerBindsLoopbackByDefault(t *testing.T) {
	env, _, _ := newEnv(t, &fakeRunner{})
	if a := env.serverAddr(); a != "127.0.0.1:8080" {
		t.Fatal(a)
	}
}

// Every published port is loopback only and every image has a pinned tag (no latest, no bare name).
func TestDevComposeBindsLoopbackAndPinsImages(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "deploy", "compose", "dev.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(b), "\n") {
		code := strings.TrimSpace(strings.SplitN(l, "#", 2)[0])
		if strings.HasPrefix(code, "ports:") && strings.Count(code, "127.0.0.1:") != strings.Count(code, `", "`)+1 {
			t.Errorf("port not bound to loopback: %s", code)
		}
		if img, ok := strings.CutPrefix(code, "image: "); ok && (strings.HasSuffix(img, ":latest") || !strings.Contains(img, ":")) {
			t.Errorf("image not pinned: %s", img)
		}
	}
}
