//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestFeatureFlagsViewAndInstanceConfig(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	for _, s := range []string{
		`INSERT INTO feature_flags (id, key, workspace_id, is_enabled) VALUES (gen_random_uuid(), 'k1', NULL, false), (gen_random_uuid(), 'k1', '` + wsA.String() + `', true),
		  (gen_random_uuid(), 'k2', NULL, true), (gen_random_uuid(), 'k3', '` + wsB.String() + `', true)`,
	} {
		if _, err := su.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	c := e.conn(t, "draqen_app", "draqen")
	if _, err := c.Exec(ctx, `SELECT 1 FROM feature_flags`); sqlState(err) != "42501" {
		t.Fatalf("direct read of feature_flags: %v", err)
	}
	read := func(ws uuid.UUID) map[string]bool {
		tx, _ := c.Begin(ctx)
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, ws); err != nil {
			t.Fatal(err)
		}
		rows, err := tx.Query(ctx, `SELECT key, is_enabled FROM feature_flags_effective`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		m := map[string]bool{}
		for rows.Next() {
			var k string
			var v bool
			_ = rows.Scan(&k, &v)
			m[k] = v
		}
		return m
	}
	a, b := read(wsA), read(wsB)
	if len(a) != 2 || !a["k1"] || !a["k2"] || len(b) != 3 || b["k1"] || !b["k2"] || !b["k3"] {
		t.Fatalf("tenant precedence or isolation wrong: A=%v B=%v", a, b)
	}
	if _, ok := read(uuid.New())["k3"]; ok {
		t.Fatal("a third workspace sees a tenant flag of B")
	}
	var n int
	if err := c.QueryRow(ctx, `SELECT count(*) FROM feature_flags_effective`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("bare session sees %d flag rows, want only the 2 instance defaults: %v", n, err)
	}
	var secret, pub int
	_ = su.QueryRow(ctx, `SELECT count(*) FILTER (WHERE is_secret OR NOT is_public), count(*) FILTER (WHERE is_public AND NOT is_secret) FROM instance_config`).Scan(&secret, &pub)
	var seen int
	if err := c.QueryRow(ctx, `SELECT count(*) FROM instance_config_public`).Scan(&seen); err != nil || seen != pub || pub == 0 {
		t.Fatalf("instance_config_public shows %d rows, want the %d public ones: %v", seen, pub, err)
	}
	if _, err := c.Exec(ctx, `SELECT value_enc FROM instance_config`); sqlState(err) != "42501" {
		t.Fatalf("direct instance_config read: %v", err)
	}
}

func TestSystemOnlyPaths(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	su, sys, app := e.conn(t, "postgres", "draqen"), e.conn(t, "draqen_system", "draqen"), e.conn(t, "draqen_app", "draqen")
	if _, err := su.Exec(ctx, `INSERT INTO job_kinds (key, queue, owner_domain, timeout_s, description) VALUES ('t.sys', 'jobs-bulk', '06', 60, 't') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	if _, err := su.Exec(ctx, `INSERT INTO jobs (id, workspace_id, queue, kind, payload, state, locked_by) VALUES ('00000000-0000-0000-0000-0000000000f1', NULL, 'jobs-bulk', 't.sys', '{"sys":1}', 'running', 'tok')`); err != nil {
		t.Fatal(err)
	}
	// jobs: the system role sees every lifecycle row, including NULL-workspace ones, but never the payload
	var n int
	if err := sys.QueryRow(ctx, `SELECT count(*) FROM jobs`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("system role sees %d job rows, want 3: %v", n, err)
	}
	if _, err := sys.Exec(ctx, `SELECT payload FROM jobs`); sqlState(err) != "42501" {
		t.Fatalf("payload read as system: %v", err)
	}
	var p *string
	if err := sys.QueryRow(ctx, `SELECT ops.system_job_payload('00000000-0000-0000-0000-0000000000f1', 'tok')`).Scan(&p); err != nil || p == nil || !strings.Contains(*p, "sys") {
		t.Fatalf("system payload: %v %v", p, err)
	}
	if err := sys.QueryRow(ctx, `SELECT ops.system_job_payload('00000000-0000-0000-0000-0000000000f1', 'wrong')`).Scan(&p); err != nil || p != nil {
		t.Fatalf("wrong token returned a payload: %v %v", p, err)
	}
	if _, err := app.Exec(ctx, `SELECT ops.system_job_payload('00000000-0000-0000-0000-0000000000f1', 'tok')`); sqlState(err) != "42501" {
		t.Fatalf("app executes the system payload function: %v", err)
	}
	// the app role never reaches NULL-workspace job rows, even with a context
	tx, _ := app.Begin(ctx)
	_, _ = tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, wsA)
	var nul int
	_ = tx.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE workspace_id IS NULL`).Scan(&nul)
	_ = tx.Rollback(ctx)
	if nul != 0 {
		t.Fatalf("app sees %d NULL-workspace jobs", nul)
	}
}

// rate_limit_buckets and daily_job_runs are system-only, nil rows included; every other tenant table stays closed to the system role.
func TestSystemOnlyBucketsAndClosedTables(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	sys, app := e.conn(t, "draqen_system", "draqen"), e.conn(t, "draqen_app", "draqen")
	var n int
	if err := sys.QueryRow(ctx, `SELECT count(*) FROM rate_limit_buckets`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("buckets as system: %d %v", n, err)
	}
	if _, err := sys.Exec(ctx, `INSERT INTO rate_limit_buckets (subject_kind, subject_id, dimension, workspace_id, level, capacity, leak_per_s, updated_at) VALUES ('ip', '1.2.3.4', 'r', NULL, 0, 1, 1, now())`); err != nil {
		t.Fatalf("global bucket as system: %v", err)
	}
	if _, err := sys.Exec(ctx, `INSERT INTO daily_job_runs (job, day) VALUES ('nil-row', '2026-11-24')`); err != nil {
		t.Fatalf("nil daily_job_runs row as system: %v", err)
	}
	for _, q := range []string{`SELECT 1 FROM rate_limit_buckets`, `SELECT 1 FROM daily_job_runs`} {
		if _, err := app.Exec(ctx, q); sqlState(err) != "42501" {
			t.Errorf("app ran %q: %v", q, err)
		}
	}
	// every other tenant table is closed to the system role without a context (its grants are column-limited)
	for _, q := range []string{`SELECT * FROM jobs`, `SELECT * FROM audit_log`, `SELECT * FROM idempotency_keys`, `SELECT * FROM change_log`} {
		if _, err := sys.Exec(ctx, q); sqlState(err) != "42501" {
			t.Errorf("system role ran %q: %v", q, err)
		}
	}
	// the relay and sealer columns work: lifecycle update only
	if _, err := sys.Exec(ctx, `UPDATE outbox SET relayed_at = now()`); err != nil {
		t.Errorf("relay mark: %v", err)
	}
	if _, err := sys.Exec(ctx, `UPDATE audit_log SET sealed_at = now() WHERE false`); err != nil {
		t.Errorf("seal column grant: %v", err)
	}
}
