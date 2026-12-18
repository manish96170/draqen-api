//go:build dbtest

package roles

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
)

const root = "../.."

// env is one throwaway container (prefix dq-u58-, started with the shared dockerargs.PGRun, removed with docker rm -fv) with the real roles script and
// the real platform migrations applied as draqen_migrate, a role that cannot create roles.
type env struct {
	addr, super, pw string
	cache           map[string]*pgx.Conn
	mig             fs.FS // migrations to apply; nil means the real tree
}

func need(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil || exec.Command("docker", "info").Run() != nil {
		if os.Getenv("DRAQEN_TEST_REQUIRE_DOCKER") == "1" {
			t.Fatal("docker is required (DRAQEN_TEST_REQUIRE_DOCKER=1)")
		}
		t.Skip("SKIPPED: docker is not available")
	}
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (e *env) dsn(user, db string) string {
	return fmt.Sprintf("postgres://%s:%s@%s/%s?sslmode=disable", user, e.pw, e.addr, db)
}

func (e *env) conn(t testing.TB, user, db string) *pgx.Conn {
	t.Helper()
	if c := e.cache[user+"/"+db]; c != nil && !c.IsClosed() {
		return c
	}
	c, err := pgx.Connect(context.Background(), e.dsn(user, db))
	if err != nil {
		t.Fatalf("connect %s: %v", user, err)
	}
	if e.cache == nil {
		e.cache = map[string]*pgx.Conn{}
	}
	e.cache[user+"/"+db] = c
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}

func startContainer(t *testing.T) *env {
	t.Helper()
	need(t)
	prefix := os.Getenv("DRAQEN_TEST_CONTAINER_PREFIX")
	if prefix == "" {
		prefix = "dq-u58-"
	}
	name := prefix + randHex(5)
	e := &env{pw: randHex(12)}
	args := dockerargs.PGRun(name, e.pw, "-c", "fsync=off", "-c", "max_connections=200")
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		t.Fatalf("cannot start postgres: %s", out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-fv", name).Run() })
	out, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		t.Fatal("no port mapping")
	}
	e.addr = strings.TrimSpace(strings.Split(string(out), "\n")[0])
	e.super = "postgres"
	var c *pgx.Conn
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(300 * time.Millisecond) {
		if c, err = pgx.Connect(context.Background(), e.dsn("postgres", "postgres")); err == nil {
			if _, err = c.Exec(context.Background(), "SELECT 1"); err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("postgres not ready: %v", err)
		}
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return e
}

func (e *env) migFS() fs.FS {
	if e.mig != nil {
		return e.mig
	}
	return os.DirFS(root + "/db/migrations")
}

func (e *env) rolesScript(t testing.TB) string {
	b, err := os.ReadFile(root + "/deploy/sql/draqen_roles.sql")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// setup creates draqen_migrate (no CREATEROLE), the database, runs the real roles script as the superuser, sets throwaway passwords on the
// login roles, then applies every platform migration as draqen_migrate. upto limits the files applied (0 = all).
func setup(t *testing.T) *env { return setupFS(t, nil) }

// setupFS is setup with another migration tree (nil: the real one).
func setupFS(t *testing.T, mig fs.FS) *env {
	t.Helper()
	e := startContainer(t)
	e.mig = mig
	ctx := context.Background()
	su := e.conn(t, "postgres", "postgres")
	steps := []string{
		fmt.Sprintf(`CREATE ROLE draqen_migrate LOGIN PASSWORD '%s' NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE`, e.pw),
		`CREATE DATABASE draqen OWNER draqen_migrate`,
		e.rolesScript(t),
	}
	for _, l := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance"} {
		steps = append(steps, fmt.Sprintf(`ALTER ROLE %s PASSWORD '%s'`, l, e.pw))
	}
	steps = append(steps, `GRANT CONNECT ON DATABASE draqen TO draqen_app, draqen_worker, draqen_system, draqen_authn, draqen_public, draqen_reporting, draqen_rollup, draqen_instance`)
	for _, s := range steps {
		if _, err := su.Exec(ctx, s, pgx.QueryExecModeSimpleProtocol); err != nil {
			t.Fatalf("setup step failed: %v", err)
		}
	}
	e.migrateUp(t)
	if mig == nil {
		e.seedIdentityParents(t)
	}
	return e
}

func (e *env) migrateUp(t testing.TB) int {
	t.Helper()
	ctx := context.Background()
	conn, err := migrate.Dial(ctx, e.dsn("draqen_migrate", "draqen"), 2*time.Minute, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	r, err := migrate.New(migrate.NewPgStore(conn, nil), e.migFS(), migrate.Options{Release: "0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Up(ctx)
	if err != nil {
		t.Fatalf("migrations: %v", err)
	}
	return len(res)
}
