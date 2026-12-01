//go:build dbtest

package security

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

func migrationsDir(t *testing.T) string {
	wd, _ := os.Getwd()
	for d := wd; d != filepath.Dir(d); d = filepath.Dir(d) {
		c := filepath.Join(d, "db", "migrations")
		if _, err := os.Stat(filepath.Join(c, migrate.ModulesFile)); err == nil {
			return c
		}
	}
	t.Fatal("db/migrations not found")
	return ""
}

// privilegedDB starts a throwaway postgres:16 container (removed with its volume at the end), applies the real migrations as the superuser
// and returns the DSN of the superuser and a second role with BYPASSRLS.
func privilegedDB(t *testing.T) (superDSN, bypassDSN string) {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	name, pw := "dq-u29-"+hex.EncodeToString(b), hex.EncodeToString(b)+"x"
	if out, err := exec.Command("docker", "run", "-d", "--rm", "--name", name, "-p", "127.0.0.1::5432", "--label", "draqen-security-suite=1",
		"--tmpfs", "/var/lib/postgresql/data", "-e", "POSTGRES_PASSWORD="+pw, "postgres:16-alpine").CombinedOutput(); err != nil {
		t.Fatalf("cannot start postgres (a skipped run is a vacuous run): %.80s", out)
	}
	boxes.Lock()
	boxes.names = append(boxes.names, name)
	boxes.Unlock()
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-fv", name).Run() })
	out, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		t.Fatal("no port")
	}
	addr := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	dsn := func(u, p string) string {
		return fmt.Sprintf("postgres://%s:%s@%s/postgres?sslmode=disable", u, p, addr)
	}
	ctx := context.Background()
	var cn *pgx.Conn
	for end := time.Now().Add(60 * time.Second); ; time.Sleep(300 * time.Millisecond) {
		if cn, err = migrate.Dial(ctx, dsn("postgres", pw), time.Minute, 30*time.Second, "postgres"); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("postgres not ready")
		}
	}
	defer cn.Close(ctx)
	roles, rerr := os.ReadFile(filepath.Join(migrationsDir(t), "..", "..", "deploy", "sql", "draqen_roles.sql"))
	if rerr != nil {
		t.Fatal("deploy/sql/draqen_roles.sql not found")
	}
	for _, s := range []string{`CREATE ROLE draqen_migrate NOSUPERUSER NOBYPASSRLS NOLOGIN`, string(roles)} {
		if _, err := cn.Exec(ctx, s, pgx.QueryExecModeSimpleProtocol); err != nil {
			t.Fatalf("role bootstrap failed (%s)", state(err))
		}
	}
	r, err := migrate.New(migrate.NewPgStore(cn, nil), os.DirFS(migrationsDir(t)), migrate.Options{Release: "0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Up(ctx); err != nil {
		t.Fatalf("migrations failed: %v", err)
	}
	for _, s := range []string{`CREATE ROLE dq_bypass LOGIN PASSWORD 'bp' NOSUPERUSER BYPASSRLS`, `GRANT ALL ON ALL TABLES IN SCHEMA public TO dq_bypass`,
		`GRANT USAGE ON SCHEMA public TO dq_bypass`} {
		if _, err := cn.Exec(ctx, s); err != nil {
			t.Fatal(state(err))
		}
	}
	return dsn("postgres", pw), dsn("dq_bypass", "bp")
}

// TestSuiteFailsThroughPrivilegedRole: the same suite, pointed at a superuser and at a BYPASSRLS role, must fail: by the role check, and
// (with the role check switched off) by the behaviour alone, so a mistaken test connection can never produce a green run.
func TestSuiteFailsThroughPrivilegedRole(t *testing.T) {
	super, bypass := privilegedDB(t)
	for name, dsn := range map[string]string{"superuser": super, "bypassrls": bypass} {
		p, err := pgxpool.New(context.Background(), dsn)
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		withRole := runSuite(context.Background(), env{pool: p, checkRole: true})
		if len(withRole.fails) == 0 || !strings.Contains(withRole.fails[0], "not running as the plain draqen_app role") {
			t.Errorf("%s: the role check did not fail the run: %v", name, withRole.fails)
		}
		behaviour := runSuite(context.Background(), env{pool: p})
		leaks := 0
		for _, f := range behaviour.fails {
			if strings.Contains(f, "reads") || strings.Contains(f, "succeeded") || strings.Contains(f, "was not refused") {
				leaks++
			}
		}
		if leaks == 0 {
			t.Errorf("%s: without the role check the behaviour alone must fail the run: %s", name, behaviour)
		}
		t.Logf("%s: role-check failures %d, behaviour failures %d (isolation leaks %d)", name, len(withRole.fails), len(behaviour.fails), leaks)
	}
}
