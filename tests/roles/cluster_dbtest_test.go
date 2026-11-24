//go:build dbtest

package roles

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

const root = "../.."

// env is one throwaway container (prefix dq-u58-, labelled, --rm, tmpfs data dir, removed with docker rm -fv) with the real roles script and
// the real platform migrations applied as draqen_migrate, a role that cannot create roles.
type env struct {
	addr, super, pw string
	cache           map[string]*pgx.Conn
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
	name := "dq-u58-" + randHex(5)
	e := &env{pw: randHex(12)}
	args := []string{"run", "-d", "--rm", "--name", name, "-p", "127.0.0.1::5432", "--label", "draqen-u58=1", "--tmpfs", "/var/lib/postgresql/data",
		"-e", "POSTGRES_PASSWORD=" + e.pw, "postgres:16-alpine", "-c", "fsync=off", "-c", "max_connections=200"}
	if out, err := exec.Command("docker", append([]string{}, args...)...).CombinedOutput(); err != nil {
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

func (e *env) rolesScript(t testing.TB) string {
	b, err := os.ReadFile(root + "/deploy/sql/draqen_roles.sql")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// setup creates draqen_migrate (no CREATEROLE), the database, runs the real roles script as the superuser, sets throwaway passwords on the
// login roles, then applies every platform migration as draqen_migrate. upto limits the files applied (0 = all).
func setup(t *testing.T) *env {
	t.Helper()
	e := startContainer(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "postgres")
	steps := []string{
		fmt.Sprintf(`CREATE ROLE draqen_migrate LOGIN PASSWORD '%s' NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE`, e.pw),
		`CREATE DATABASE draqen OWNER draqen_migrate`,
		e.rolesScript(t),
		`GRANT draqen_definer TO draqen_migrate`,
	}
	for _, l := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting"} {
		steps = append(steps, fmt.Sprintf(`ALTER ROLE %s PASSWORD '%s'`, l, e.pw))
	}
	steps = append(steps, `GRANT CONNECT ON DATABASE draqen TO draqen_app, draqen_worker, draqen_system, draqen_authn, draqen_public, draqen_reporting`)
	for _, s := range steps {
		if _, err := su.Exec(ctx, s, pgx.QueryExecModeSimpleProtocol); err != nil {
			t.Fatalf("setup step failed: %v", err)
		}
	}
	e.migrateUp(t)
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
	r, err := migrate.New(migrate.NewPgStore(conn, nil), os.DirFS(root+"/db/migrations"), migrate.Options{Release: "0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Up(ctx)
	if err != nil {
		t.Fatalf("migrations: %v", err)
	}
	return len(res)
}

// expectMigrationFailure applies the migrations and requires ops.check_roles to refuse with the given text; a failed run leaves no
// half-applied roles migration (each file is one transaction).
func (e *env) expectMigrationFailure(t testing.TB, contains string) {
	t.Helper()
	ctx := context.Background()
	conn, err := migrate.Dial(ctx, e.dsn("draqen_migrate", "draqen"), 2*time.Minute, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	r, err := migrate.New(migrate.NewPgStore(conn, nil), os.DirFS(root+"/db/migrations"), migrate.Options{Release: "0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Up(ctx); err == nil || !strings.Contains(err.Error(), contains) {
		t.Fatalf("want a refusal mentioning %q, got %v", contains, err)
	}
}
