//go:build spikes

package db

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Opt-in Neon smoke (F00 U55): `DRAQEN_NEON_SMOKE=1 go test -tags spikes -run TestNeonSmoke ./internal/platform/db`. The owner exports
// DATABASE_URL (pooled) and DATABASE_URL_UNPOOLED of the spikes branch in the PROCESS ENVIRONMENT; the test never reads a file and
// never prints, logs or returns a URL, host or password: failures carry the step name and SQLSTATE only. It skips (reported as skipped,
// not passed) when any variable is missing. Everything it creates is a throwaway schema and role with a random name, dropped on exit.
func smokeEnv(t *testing.T) (pooled, direct string) {
	t.Helper()
	pooled, direct = os.Getenv("DATABASE_URL"), os.Getenv("DATABASE_URL_UNPOOLED")
	if os.Getenv("DRAQEN_NEON_SMOKE") != "1" || pooled == "" || direct == "" {
		t.Skip("DRAQEN_NEON_SMOKE, DATABASE_URL or DATABASE_URL_UNPOOLED not set: skipped, not passed")
	}
	checkTarget(t, pooled, direct)
	return pooled, direct
}

// checkTarget refuses any write unless both URLs point at the reviewed spikes endpoint: the owner sets DRAQEN_NEON_SMOKE_ENDPOINT to the
// endpoint id (ep-...) of the spikes branch; the pooled host must be that endpoint plus -pooler, the direct host exactly that endpoint,
// and both must name the same database. A mismatch fails with no host, user or password in the message.
func checkTarget(t *testing.T, pooled, direct string) {
	t.Helper()
	ep := os.Getenv("DRAQEN_NEON_SMOKE_ENDPOINT")
	if !strings.HasPrefix(ep, "ep-") || strings.ContainsAny(ep, "./: ") {
		t.Skip("DRAQEN_NEON_SMOKE_ENDPOINT (the reviewed spikes endpoint id, ep-...) not set: skipped, not passed")
	}
	p, perr := url.Parse(pooled)
	d, derr := url.Parse(direct)
	if perr != nil || derr != nil {
		t.Fatal("step check-target: invalid connection string (value withheld)")
	}
	if !strings.HasPrefix(p.Hostname(), ep+"-pooler.") || !strings.HasPrefix(d.Hostname(), ep+".") || p.Path != d.Path {
		t.Fatal("step check-target: DATABASE_URL and DATABASE_URL_UNPOOLED do not both match DRAQEN_NEON_SMOKE_ENDPOINT and one database; refusing to write")
	}
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func asRole(t *testing.T, raw, role, pw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal("step parse-url: invalid connection string (value withheld)")
	}
	u.User = url.UserPassword(role, pw)
	return u.String()
}

// connectWake mirrors the wake retry rule: only a connect-class failure (nothing ran yet) is retried, with a counted attempt.
func connectWake(ctx context.Context, dsn string) (*pgx.Conn, int, error) {
	var err error
	for attempt := 1; attempt <= 4; attempt++ {
		var c *pgx.Conn
		if c, err = pgx.Connect(ctx, dsn); err == nil {
			return c, attempt, nil
		}
		var pce *pgconn.ConnectError
		if !isWake(err) && !errors.As(err, &pce) {
			return nil, attempt, err
		}
		time.Sleep(time.Duration(attempt) * 300 * time.Millisecond)
	}
	return nil, 4, err
}

func TestNeonSmoke(t *testing.T) {
	pooled, direct := smokeEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	owner, _, err := connectWake(ctx, direct)
	if err != nil {
		t.Fatalf("step connect-direct: sqlstate %q", sqlState(err))
	}
	defer owner.Close(context.Background())
	sfx := randHex(6)
	role, schema, pw := "draqen_smoke_"+sfx, "draqen_smoke_"+sfx, randHex(24)+"Aa1"
	step := func(name, sql string, args ...any) {
		t.Helper()
		if _, err := owner.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("step %s: sqlstate %q", name, sqlState(err))
		}
	}
	defer func() {
		bg, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		for _, q := range []string{"DROP SCHEMA IF EXISTS " + schema + " CASCADE", "DROP OWNED BY " + role, "DROP ROLE IF EXISTS " + role} {
			if _, err := owner.Exec(bg, q); err != nil {
				t.Errorf("cleanup step failed (sqlstate %q): drop schema and role %q by hand on the spikes branch", sqlState(err), schema)
			}
		}
	}()
	seedSmoke(step, role, schema, pw)

	app, attempts, err := connectWake(ctx, asRole(t, pooled, role, pw))
	if err != nil {
		t.Fatalf("step connect-pooled: sqlstate %q", sqlState(err))
	}
	defer app.Close(context.Background())
	t.Logf("wake-retry path: connected after %d attempt(s)", attempts)
	count := func(ws string) int {
		tx, err := app.Begin(ctx)
		if err != nil {
			t.Fatalf("step begin: sqlstate %q", sqlState(err))
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, "SELECT set_config('app.workspace_id', $1, true)", ws); err != nil {
			t.Fatalf("step set-context: sqlstate %q", sqlState(err))
		}
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+schema+".items").Scan(&n); err != nil {
			t.Fatalf("step read: sqlstate %q", sqlState(err))
		}
		return n
	}
	if n := count("00000000-0000-0000-0000-00000000000a"); n != 1 {
		t.Fatalf("RLS read for workspace a: %d rows, want 1", n)
	}
	if n := count(""); n != 0 {
		t.Fatalf("no tenant context must see zero rows, saw %d", n)
	}
	var bypass bool
	if err := app.QueryRow(ctx, "SELECT rolbypassrls FROM pg_roles WHERE rolname = current_user").Scan(&bypass); err != nil || bypass {
		t.Fatalf("smoke role must be NOBYPASSRLS (sqlstate %q)", sqlState(err))
	}
}

func seedSmoke(step func(name, sql string, args ...any), role, schema, pw string) {
	step("create-role", "CREATE ROLE "+role+" LOGIN PASSWORD '"+pw+"' NOSUPERUSER NOBYPASSRLS NOINHERIT")
	step("create-schema", "CREATE SCHEMA "+schema)
	step("create-table", "CREATE TABLE "+schema+".items (workspace_id uuid NOT NULL, v int NOT NULL)")
	step("rls", "ALTER TABLE "+schema+".items ENABLE ROW LEVEL SECURITY; ALTER TABLE "+schema+".items FORCE ROW LEVEL SECURITY")
	step("policy", "CREATE POLICY tenant ON "+schema+".items USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid)")
	step("seed", "INSERT INTO "+schema+".items VALUES ('00000000-0000-0000-0000-00000000000a', 1), ('00000000-0000-0000-0000-00000000000b', 2)")
	step("grant", "GRANT USAGE ON SCHEMA "+schema+" TO "+role+"; GRANT SELECT ON "+schema+".items TO "+role)
}
