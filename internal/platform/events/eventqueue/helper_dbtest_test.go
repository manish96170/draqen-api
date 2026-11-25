//go:build dbtest

package eventqueue_test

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

	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerreq"
)

// Integration suite: `go test -tags dbtest ./internal/platform/events/eventqueue`. One postgres:16-alpine container (name prefix dq-f46-, label,
// --rm, data directory on tmpfs) is started per test binary and each test clones a database from a template that holds the REAL platform
// migrations (migrate.Load) applied as draqen_migrate after the REAL roles script (deploy/sql/draqen_roles.sql, U58); nothing is stubbed. Skipped
// Docker is a failure under DRAQEN_TEST_REQUIRE_DOCKER=1.
type cluster struct {
	once sync.Once
	name string
	base string // printf format: user, password, database
	pw   string
	err  error
}

var cl cluster

func TestMain(m *testing.M) {
	code := m.Run()
	if cl.name != "" {
		_ = exec.Command("docker", "rm", "-fv", cl.name).Run()
	}
	os.Exit(code)
}

func start() {
	if _, err := exec.LookPath("docker"); err != nil {
		cl.err = fmt.Errorf("docker not available")
		return
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	cl.name, cl.pw = "dq-f46-"+hex.EncodeToString(b), hex.EncodeToString(b)
	out, err := exec.Command("docker", append(dockerargs.PGRun(cl.name, cl.pw), "-c", "fsync=off", "-c", "max_connections=400")...).CombinedOutput()
	if err != nil {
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

func (c *cluster) dsn(u, p, d string) string {
	return fmt.Sprintf(c.base, u, p, d)
}

func buildTemplate() error {
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, cl.dsn("postgres", cl.pw, "postgres"))
	if err != nil {
		return err
	}
	defer admin.Close(ctx)
	script, err := os.ReadFile("../../../../deploy/sql/draqen_roles.sql")
	if err != nil {
		return err
	}
	for _, step := range []string{
		fmt.Sprintf(`CREATE ROLE draqen_migrate LOGIN PASSWORD '%s' NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE`, cl.pw),
		`CREATE DATABASE tpl OWNER draqen_migrate`,
		string(script),
		`ALTER ROLE draqen_app PASSWORD 'apppw'`,
		`ALTER ROLE draqen_system PASSWORD 'syspw'`,
	} {
		if _, err = admin.Exec(ctx, step, pgx.QueryExecModeSimpleProtocol); err != nil {
			return fmt.Errorf("roles bootstrap: %w", err)
		}
	}
	t, err := pgx.Connect(ctx, cl.dsn("draqen_migrate", cl.pw, "tpl"))
	if err != nil {
		return err
	}
	defer t.Close(ctx)
	_, files, err := migrate.Load(os.DirFS("../../../../db/migrations"))
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.Module != "platform" {
			continue
		}
		for _, stmt := range f.Up {
			if _, err := t.Exec(ctx, stmt); err != nil {
				return fmt.Errorf("%s: %w", f.Name, err)
			}
		}
	}
	fx, err := pgx.Connect(ctx, cl.dsn("postgres", cl.pw, "tpl"))
	if err != nil {
		return err
	}
	defer fx.Close(ctx)
	_, err = fx.Exec(ctx, contractFixture, pgx.QueryExecModeSimpleProtocol)
	return err
}

// env is one cloned database: the superuser connection and the DSNs of the two roles.
type env struct {
	admin    *pgx.Conn
	app, sys string
}

func startPG(t *testing.T) env {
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
