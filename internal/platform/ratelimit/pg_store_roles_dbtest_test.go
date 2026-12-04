//go:build dbtest

package ratelimit_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

func sqlState(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func connect(t testing.TB, dsn string) *pgx.Conn {
	t.Helper()
	c, err := pgx.Connect(bg, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(bg) })
	return c
}

// The system role has no privilege of any kind on the table (the exception of 01 4.5 test 4 ended with #51) and reaches it only through the two
// definer functions; the app role has neither. Every direct statement is refused with 42501.
func TestSystemAndAppHaveNoPrivilegeOnRateLimitBuckets(t *testing.T) {
	e := startPG(t)
	for _, role := range []string{"draqen_system", "draqen_app", "draqen_worker"} {
		if n := e.scalar(t, `SELECT count(*) FROM (SELECT 1 WHERE has_table_privilege($1, 'public.rate_limit_buckets', 'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
 OR has_any_column_privilege($1, 'public.rate_limit_buckets', 'SELECT,INSERT,UPDATE,REFERENCES')) x`, role); n != 0 {
			t.Errorf("%s holds a privilege on rate_limit_buckets", role)
		}
	}
	for _, dsn := range []string{e.sys, e.app} {
		c := connect(t, dsn)
		for _, q := range []string{`SELECT 1 FROM rate_limit_buckets`, `INSERT INTO rate_limit_buckets (subject_kind, subject_id, dimension, level, capacity, leak_per_s, updated_at) VALUES ('user','x','y',0,1,0,now())`,
			`UPDATE rate_limit_buckets SET level = 0`, `DELETE FROM rate_limit_buckets`, `TRUNCATE rate_limit_buckets`} {
			if _, err := c.Exec(bg, q); sqlState(err) != "42501" {
				t.Errorf("%q: %v, want 42501", q, err)
			}
		}
	}
	if _, err := connect(t, e.app).Exec(bg, `SELECT * FROM ops.limiter_merge_bucket(NULL, 'user', 'x', 'requests', 1, 1, 0)`); sqlState(err) != "42501" {
		t.Errorf("the app role executed the definer function: %v", err)
	}
	if n := e.scalar(t, `SELECT count(*) FROM pg_policies WHERE tablename = 'rate_limit_buckets' AND policyname = 'system_buckets'`); n != 0 {
		t.Errorf("the inert system_buckets policy survived the contract migration")
	}
	if n := e.scalar(t, `SELECT count(*) FROM pg_roles WHERE rolname = 'draqen_system' AND (rolsuper OR rolbypassrls OR rolcreaterole)`); n != 0 {
		t.Error("the system role is privileged")
	}
}

// A store over a profile without a system pool must fail, never fall back to the app (or any other) pool.
func TestNoFallbackWithoutSystemPool(t *testing.T) {
	e := startPG(t)
	d, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileAPI, AppDSN: e.app, PoolMax: 4}, nil)
	if err != nil {
		t.Skip("the api profile is not constructible here: ", err)
	}
	t.Cleanup(d.Close)
	s, _ := ratelimit.NewPgStore(d)
	if _, err := s.Merge(bg, []ratelimit.Delta{{Key: key(wsA, "u"), Cost: 1, Capacity: 10}}); err == nil {
		t.Fatal("a merge succeeded without a system pool")
	}
	if n := e.scalar(t, `SELECT count(*) FROM rate_limit_buckets`); n != 0 {
		t.Fatalf("%d buckets were written", n)
	}
}

// The primary key has no workspace: the definer refuses a key that another workspace holds (23505), and the store never sends one because its
// subject id carries the workspace (B10). Global subjects have a NULL workspace_id.
func TestKeyIsWorkspaceInclusiveAndGlobalIsNull(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	ds := []ratelimit.Delta{{Key: key(wsA, "u"), Cost: 1, Capacity: 10}, {Key: key(wsB, "u"), Cost: 2, Capacity: 10}, {Key: key(ratelimit.BucketKey{}.Workspace, "u"), Cost: 3, Capacity: 10}}
	if _, err := s.Merge(bg, ds); err != nil {
		t.Fatal(err)
	}
	if n := e.scalar(t, `SELECT count(*) FROM rate_limit_buckets WHERE (workspace_id IS NULL AND subject_id = 'g:u') OR (workspace_id = $1 AND subject_id = 'w:' || $1::text || ':u') OR (workspace_id = $2)`, wsA, wsB); n != 3 {
		t.Fatalf("%d of 3 expected rows (global with NULL workspace, one per workspace)", n)
	}
	c := connect(t, e.sys)
	if _, err := c.Exec(bg, `SELECT * FROM ops.limiter_merge_bucket($1, 'user', 'w:'||$2::text||':u', 'requests', 1, 10, 0)`, wsB, wsA); sqlState(err) != "23505" {
		t.Fatalf("a key held by another workspace: %v, want 23505", err)
	}
}
