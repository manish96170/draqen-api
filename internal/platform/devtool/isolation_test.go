package devtool

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// The dev and Floci projects use distinct prefixes, so no choice of DQ_COMPOSE_PROJECT in any checkout makes them equal, and the same
// slug in two checkouts gives two projects.
func TestProjectNamesCannotCollide(t *testing.T) {
	slugs := []string{"alpha", "alpha-floci", "alpha-dev", "floci", "dq-floci-alpha", "DQ Dev/Alpha"}
	seen := map[string]string{}
	for _, s := range slugs {
		for _, root := range []string{t.TempDir(), t.TempDir()} {
			env, _, _ := newEnv(t, &fakeRunner{}, "DQ_COMPOSE_PROJECT", s)
			env.Root = root
			for _, p := range []string{env.project(), env.flociProject()} {
				if prev, dup := seen[p]; dup {
					t.Fatalf("%q collides with %s", p, prev)
				}
				seen[p] = s + " " + root
			}
			if !strings.HasPrefix(env.project(), "dq-dev-") || !strings.HasPrefix(env.flociProject(), "dq-floci-") {
				t.Fatalf("%s %s", env.project(), env.flociProject())
			}
		}
	}
	a, _, _ := newEnv(t, &fakeRunner{}, "DQ_COMPOSE_PROJECT", "alpha-floci")
	b, _, _ := newEnv(t, &fakeRunner{}, "DQ_COMPOSE_PROJECT", "alpha")
	a.Root, b.Root = t.TempDir(), a.Root
	if a.project() == b.flociProject() || a.flociProject() == b.project() {
		t.Fatal("the alpha-floci/alpha case collides")
	}
}

func TestDevTargetRules(t *testing.T) {
	cases := []struct {
		stage, dsn string
		remote     bool
		ok         bool
	}{
		{"", "postgres://u:p@localhost:5/d", false, true}, {"", "postgres://u:p@127.0.0.1:5/d", false, true}, {"", "postgres://u@[::1]:5/d", false, true},
		{"", "postgres://u:p@db.example.com/d", false, false}, {"dev", "postgres://u:p@db.example.com/d", false, false},
		{"dev", "postgres://u:p@db.example.com/d", true, true}, {"", "postgres://u:p@db.example.com/d", true, false},
		{"production", "postgres://u:p@db.example.com/d", true, false}, {"test", "postgres://u:p@db.example.com/d", true, false},
		{"dev", "postgres://u:p@localhost:5/d?host=192.0.2.1&sslmode=require", false, false}, {"dev", "postgres://u:p@localhost:5/d?host=127.0.0.1,192.0.2.1", false, false},
		{"dev", "postgres://u:p@localhost:5/d?host=/var/run/postgresql", false, true}, {"dev", "postgres://u:p@localhost:5/d?host=192.0.2.1", true, true},
		{"", "postgres://u:p@localhost:5/d?host=192.0.2.1", true, false}, {"dev", "postgres://u:p@localhost:5/d?hostaddr=192.0.2.1", true, false},
		{"dev", "postgres://u:p@localhost:5/d?service=x", false, false}, {"dev", "postgres://u:p@localhost:5/d?passfile=/x", false, false},
		{"dev", "host=db user=x", false, false}, {"dev", "mysql://u@localhost/d", false, false}, {"dev", "", true, false},
	}
	for _, c := range cases {
		env, _, _ := newEnv(t, &fakeRunner{}, "STAGE", c.stage)
		got, err := env.devTarget(c.dsn, c.remote)
		if (err == nil) != c.ok {
			t.Errorf("%+v: %q %v", c, got, err)
		}
	}
}

// Inherited DB_*_DSN variables never reach the migration or the server; dq dev uses its own compose Postgres.
func TestDevIgnoresInheritedDatabaseVariables(t *testing.T) {
	var srv Cmd
	r := &fakeRunner{run: func(_ context.Context, c Cmd) error { srv = c; return errors.New("exit status 1") }}
	env, _, _ := newEnv(t, r, "DB_MIGRATE_DSN", "postgres://x:y@prod.example.com/db", "DB_APP_DSN", "postgres://x:y@prod.example.com/db",
		"DB_SYSTEM_DSN", "postgres://x:y@prod.example.com/db", "DB_APP_DSN_SSM", "/p", "PG_PORT", "55432", "HTTP_ADDR", freeAddr(t))
	var seen []string
	env.Migrate = func(_ context.Context, get func(string) string, _ []string) error {
		seen = append(seen, get("DB_MIGRATE_DSN"), get("DB_APP_DSN"), get("DB_SYSTEM_DSN"), get("DB_APP_DSN_SSM"))
		return nil
	}
	run(env, "dev", "--no-seed", "--timeout", "2s")
	dev := "postgres://draqen_owner:draqen_dev@localhost:55432/draqen?sslmode=disable"
	if !slices.Equal(seen, []string{dev, dev, "", ""}) {
		t.Fatalf("migrate saw %v", seen)
	}
	if !slices.Contains(srv.Env, "DB_APP_DSN="+dev) || !slices.Contains(srv.Unset, "DB_SYSTEM_DSN") || !slices.Contains(srv.Unset, "DB_APP_DSN_SSM") {
		t.Fatalf("server env %v unset %v", srv.Env, srv.Unset)
	}
	for _, kv := range srv.Env {
		if strings.Contains(kv, "prod.example.com") {
			t.Fatal("inherited DSN reached the server: " + kv)
		}
	}
	seen = nil
	run(env, "dev", "--no-seed", "--timeout", "2s", "--dsn", "postgres://a:b@127.0.0.1:6/x")
	if seen[0] != "postgres://a:b@127.0.0.1:6/x" {
		t.Fatalf("--dsn: %v", seen)
	}
}

func TestMigrateGuardAndHelpAndUsage(t *testing.T) {
	var calls [][]string
	mk := func(stage string) Env {
		env, _, _ := newEnv(t, &fakeRunner{}, "STAGE", stage)
		env.Migrate = func(_ context.Context, _ func(string) string, a []string) error { calls = append(calls, a); return nil }
		return env
	}
	for _, args := range [][]string{{"down", "-yes"}, {"repair"}, {"bogus"}} {
		calls = nil
		if c := run(mk("production"), append([]string{"migrate"}, args...)...); c != ExitFail || len(calls) != 0 {
			t.Errorf("production %v: exit %d calls %v", args, c, calls)
		}
		if c := run(mk("dev"), append([]string{"migrate"}, args...)...); c != 0 || len(calls) != 1 {
			t.Errorf("dev %v: exit %d calls %v", args, c, calls)
		}
	}
	for _, sub := range []string{"up", "status", "new"} {
		calls = nil
		if c := run(mk("production"), "migrate", sub); c != 0 || len(calls) != 1 {
			t.Errorf("production %s: %d %v", sub, c, calls)
		}
	}
	for _, sub := range []string{"up", "down", "status", "repair", "new"} {
		calls = nil
		env := mk("production")
		out := env.Stdout.(*syncBuf)
		if c := run(env, "migrate", sub, "--help"); c != 0 || len(calls) != 0 || !strings.Contains(out.String(), "usage: dq migrate") {
			t.Errorf("%s --help: %d %q", sub, c, out.String())
		}
	}
	env := mk("dev")
	env.Migrate = func(context.Context, func(string) string, []string) error { return ErrUsage }
	if c := run(env, "migrate", "up", "--nope"); c != ExitUsage {
		t.Errorf("usage error exit %d", c)
	}
}

func TestServerChildDropsEveryDatabaseSecretVariable(t *testing.T) {
	for k, want := range map[string]bool{"DB_MIGRATE_DSN_FILE": true, "DB_APP_FILE": true, "DB_SYSTEM_DSN": true, "DB_APP_DSN_SECRET_ARN": true,
		"DB_POOL_MAX": false, "STAGE": false, "HTTP_ADDR": false} {
		if isDBSecretVar(k) != want {
			t.Errorf("%s: want %v", k, want)
		}
	}
	var srv Cmd
	r := &fakeRunner{run: func(_ context.Context, c Cmd) error { srv = c; return errors.New("x") }}
	env, _, _ := newEnv(t, r, "HTTP_ADDR", freeAddr(t))
	env.Migrate = migrateRecorder(new([]string))
	run(env, "dev", "--no-seed", "--timeout", "1s")
	if !srv.NoDB {
		t.Fatal("the server child keeps inherited DB_*_FILE variables")
	}
}
