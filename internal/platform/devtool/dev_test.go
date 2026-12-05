package devtool

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().String()
}

func migrateRecorder(order *[]string) MigrateFunc {
	return func(_ context.Context, get func(string) string, a []string) error {
		*order = append(*order, "migrate "+strings.Join(a, " ")+" "+get("DB_MIGRATE_DSN"))
		return nil
	}
}

// With --stub the stack comes up in the documented order and /v1/health answers well inside the 60 s budget.
func TestDevStubServesHealthAfterInfraAndMigrate(t *testing.T) {
	r := &fakeRunner{}
	addr := freeAddr(t)
	env, out, errb := newEnv(t, r, "HTTP_ADDR", addr, "PG_PORT", "55432", "DQ_COMPOSE_PROJECT", "t-dev")
	var order []string
	env.Migrate = migrateRecorder(&order)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	go func() { done <- Main(ctx, env, []string{"dev", "--stub", "--no-seed"}) }()
	deadline := time.After(10 * time.Second)
	for !strings.Contains(out.String(), "healthy") {
		select {
		case c := <-done:
			t.Fatalf("exited early %d: %s", c, errb.String())
		case <-deadline:
			t.Fatalf("no health: %s %s", out.String(), errb.String())
		case <-time.After(20 * time.Millisecond):
		}
	}
	resp, err := http.Get("http://" + addr + "/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	cancel()
	if c := <-done; c != 0 {
		t.Fatalf("exit %d: %s", c, errb.String())
	}
	if !hasLine(r.lines(), "compose -p "+env.project()+" -f deploy/compose/dev.yml up -d --wait postgres mailpit") {
		t.Fatalf("%v", r.lines())
	}
	if len(order) != 1 || !strings.Contains(order[0], "up postgres://draqen_owner:draqen_dev@localhost:55432/draqen") {
		t.Fatalf("migrate %v", order)
	}
	if !strings.Contains(errb.String(), "dev stub") {
		t.Fatal("the stub must announce itself")
	}
}

// The real server stops at start-up while ports are missing: dq dev fails, never claims health, and says where to look.
func TestDevFailsWhenTheServerStopsForMissingPorts(t *testing.T) {
	r := &fakeRunner{run: func(_ context.Context, c Cmd) error {
		_, _ = fmt.Fprintln(c.Stderr, "server: start failed: bootstrap: missing ports for profile api: FlagsSource (open items 2)")
		return errors.New("exit status 1")
	}}
	env, out, errb := newEnv(t, r, "HTTP_ADDR", freeAddr(t))
	env.Migrate = migrateRecorder(new([]string))
	if c := Main(context.Background(), env, []string{"dev", "--no-seed", "--timeout", "5s"}); c != ExitFail {
		t.Fatalf("exit %d", c)
	}
	e := errb.String()
	if !strings.Contains(e, "missing ports for profile api: FlagsSource") || !strings.Contains(e, "open item 2") || strings.Contains(out.String(), "healthy") {
		t.Fatalf("%s | %s", out.String(), e)
	}
	if !hasLine(r.lines(), "go run -tags eventcat ./cmd/server") {
		t.Fatal(r.lines())
	}
}

func TestDevTimesOutWhenHealthNeverAnswers(t *testing.T) {
	r := &fakeRunner{run: func(ctx context.Context, _ Cmd) error { <-ctx.Done(); return ctx.Err() }}
	env, _, errb := newEnv(t, r, "HTTP_ADDR", freeAddr(t))
	env.Migrate = migrateRecorder(new([]string))
	if c := Main(context.Background(), env, []string{"dev", "--no-seed", "--timeout", "600ms"}); c != ExitFail || !strings.Contains(errb.String(), "did not answer 200") {
		t.Fatalf("%d %s", c, errb.String())
	}
}

func TestDevSeedsOnceAndSkipsWhenOpen(t *testing.T) {
	r := &fakeRunner{}
	env, _, errb := newEnv(t, r, "HTTP_ADDR", freeAddr(t))
	env.Migrate = migrateRecorder(new([]string))
	var n int
	env.Seed = func(context.Context, SeedRequest) error { n++; return nil }
	for range 2 {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		Main(ctx, env, []string{"dev", "--stub"})
		cancel()
	}
	if n != 1 {
		t.Fatalf("seeded %d times, want once", n)
	}
	env.Seed = nil
	env.Root = t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	Main(ctx, env, []string{"dev", "--stub"})
	if !strings.Contains(errb.String(), "seed skipped") {
		t.Fatal(errb.String())
	}
}

func TestUpDownAndOpenDeploy(t *testing.T) {
	r := &fakeRunner{}
	env, _, _ := newEnv(t, r)
	if c := Main(context.Background(), env, []string{"up", "--down"}); c != 0 || !hasLine(r.lines(), "-p "+env.flociProject()+" -f deploy/compose/dev.yml --profile floci down") {
		t.Fatalf("%d %v", c, r.lines())
	}
	srv := httptest.NewServer(http.NotFoundHandler()) // any answer counts as Floci being reachable
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	r2 := &fakeRunner{}
	env2, _, errb := newEnv(t, r2, "FLOCI_PORT", fmt.Sprint(port))
	if c := Main(context.Background(), env2, []string{"up", "--timeout", "5s"}); c != ExitOpen || !strings.Contains(errb.String(), "deploy/cdk has no app") {
		t.Fatalf("%d %s", c, errb.String())
	}
	if !hasLine(r2.lines(), "--profile floci up -d") || !hasLine(r2.lines(), "make build-arm64") {
		t.Fatal(r2.lines())
	}
}
