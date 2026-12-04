//go:build dbtest

package ratelimit_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
)

// Integration suite: `go test -tags dbtest ./internal/platform/ratelimit`. One postgres container (name prefix dq-u97-, testkit label, --rm, tmpfs)
// per test binary; every test clones a database from a template that holds the REAL platform migrations (applied as draqen_migrate after the
// REAL roles script). Nothing is stubbed. Docker missing is a failure under DRAQEN_TEST_REQUIRE_DOCKER=1.
type cluster struct {
	once       sync.Once
	name, base string
	pw         string
	err        error
}

var cl cluster

func TestMain(m *testing.M) {
	code := m.Run()
	if cl.name != "" {
		_ = exec.Command("docker", "rm", "-fv", cl.name).Run()
	}
	os.Exit(code)
}

func (c *cluster) dsn(u, p, d string) string { return fmt.Sprintf(c.base, u, p, d) }

func start() {
	if _, err := exec.LookPath("docker"); err != nil {
		cl.err = fmt.Errorf("docker not available")
		return
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	cl.name, cl.pw = "dq-u97-"+hex.EncodeToString(b), hex.EncodeToString(b)
	if out, err := exec.Command("docker", append(dockerargs.PGRun(cl.name, cl.pw), "-c", "fsync=off", "-c", "max_connections=300")...).CombinedOutput(); err != nil {
		cl.err = fmt.Errorf("cannot start postgres container: %s", out)
		return
	}
	pout, err := exec.Command("docker", "port", cl.name, "5432/tcp").Output()
	if err != nil {
		cl.err = fmt.Errorf("no port mapping")
		return
	}
	cl.base = fmt.Sprintf("postgres://%%s:%%s@%s/%%s?sslmode=disable", strings.TrimSpace(strings.Split(string(pout), "\n")[0]))
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(300 * time.Millisecond) {
		c, err := pgx.Connect(context.Background(), cl.dsn("postgres", cl.pw, "postgres"))
		if err == nil {
			_, err = c.Exec(context.Background(), "SELECT 1")
			_ = c.Close(context.Background())
		}
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			cl.err = fmt.Errorf("postgres did not become ready")
			return
		}
	}
	cl.err = buildTemplate()
}

// env is one cloned database: the superuser connection (fixtures and time control only) and the DSNs of the two runtime roles.
type env struct {
	admin    *pgx.Conn
	app, sys string
}

func startPG(t testing.TB) env {
	t.Helper()
	cl.once.Do(start)
	if cl.err != nil {
		dockerreq.Unavailable(t, "%v", cl.err)
	}
	ctx := context.Background()
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := "t" + hex.EncodeToString(b)
	root, err := pgx.Connect(ctx, cl.dsn("postgres", cl.pw, "postgres"))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close(ctx)
	if _, err = root.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE tpl"); err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.Connect(ctx, cl.dsn("postgres", cl.pw, name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = admin.Close(ctx)
		if c, err := pgx.Connect(ctx, cl.dsn("postgres", cl.pw, "postgres")); err == nil {
			_, _ = c.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
			_ = c.Close(ctx)
		}
	})
	return env{admin, cl.dsn("draqen_app", "apppw", name), cl.dsn("draqen_system", "syspw", name)}
}
