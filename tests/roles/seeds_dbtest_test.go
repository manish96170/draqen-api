//go:build dbtest

package roles

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

var wsA, wsB = uuid.MustParse("00000000-0000-0000-0000-00000000000a"), uuid.MustParse("00000000-0000-0000-0000-00000000000b")

var seeds = map[string]string{
	"workspace_sync":                  `INSERT INTO workspace_sync (workspace_id) VALUES ($1)`,
	"outbox":                          `INSERT INTO outbox (id, workspace_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key) VALUES (gen_random_uuid(), $1, 0, 'x', 'x', gen_random_uuid(), 'k', '{}', '{}', 'k')`,
	"change_log":                      `INSERT INTO change_log (workspace_id, sync_id, seq, entity_type, entity_id, action, scope, audience, channels) VALUES ($1, 1, 0, 'Issue', gen_random_uuid(), 'create', '{}', '{}', '{}')`,
	"consumer_inbox":                  `INSERT INTO consumer_inbox (consumer, event_id, workspace_id) VALUES ('c', gen_random_uuid(), $1)`,
	"audit_log":                       `INSERT INTO audit_log (id, workspace_id, payload_hash, actor_type, action, category) VALUES (gen_random_uuid(), $1, '\x00', 'user', 'a', 'config')`,
	"audit_payloads":                  `INSERT INTO audit_payloads (id, workspace_id) VALUES (gen_random_uuid(), $1)`,
	"jobs":                            `INSERT INTO jobs (id, workspace_id, queue, kind, payload) VALUES (gen_random_uuid(), $1, 'jobs-bulk', 'event.dispatch', '{"s":"SECRET"}')`,
	"daily_job_runs":                  `INSERT INTO daily_job_runs (workspace_id, job, day) VALUES ($1, 'j', '2026-11-24')`,
	"idempotency_keys":                `INSERT INTO idempotency_keys (workspace_id, credential_ref, scope, key, request_hash) VALUES ($1, 'c', 's', 'k', '\x00')`,
	"workspace_plans":                 `INSERT INTO workspace_plans (workspace_id) VALUES ($1)`,
	"workspace_entitlement_overrides": `INSERT INTO workspace_entitlement_overrides (id, workspace_id, feature_key, value, reason, created_by_id) VALUES (gen_random_uuid(), $1, (SELECT key FROM feature_registry LIMIT 1), 'true', 'r', gen_random_uuid())`,
	"usage_counters":                  `INSERT INTO usage_counters (workspace_id, metric, period_start) VALUES ($1, 'api_requests', '2026-11-01')`,
	"rate_limit_buckets":              `INSERT INTO rate_limit_buckets (subject_kind, subject_id, dimension, workspace_id, level, capacity, leak_per_s, updated_at) VALUES ('user', gen_random_uuid()::text, 'r', $1, 0, 10, 0.1, now())`,
	"rate_limit_overrides":            `INSERT INTO rate_limit_overrides (id, workspace_id, subject_kind, reason) VALUES (gen_random_uuid(), $1, 'workspace', 'r')`,
	"api_usage_hourly":                `INSERT INTO api_usage_hourly (workspace_id, hour, credential_kind, credential_id, endpoint) VALUES ($1, '2026-11-24 10:00:00+00', 'api_key', gen_random_uuid(), 'e')`,
	"feature_flags":                   `INSERT INTO feature_flags (id, key, workspace_id) VALUES (gen_random_uuid(), 'f', $1)`,
	"settings":                        `INSERT INTO settings (workspace_id, scope_type, scope_id, key, value) VALUES ($1, 'workspace', $1, 'seed.flag', 'true')`,
}

func (e *env) seed(t testing.TB) {
	t.Helper()
	su := e.conn(t, "postgres", "draqen")
	// the superuser bypasses RLS, so these inserts do not need a context
	if _, err := su.Exec(context.Background(), seedFlagDef); err != nil {
		t.Fatalf("seed setting_defs: %v", err)
	}
	for tbl, q := range seeds {
		for _, ws := range []uuid.UUID{wsA, wsB} {
			if _, err := su.Exec(context.Background(), q, ws); err != nil {
				t.Fatalf("seed %s: %v", tbl, err)
			}
		}
	}
}

func sqlState(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func (e *env) tenantTables(t testing.TB) []string {
	return column(t, e, `SELECT c.relname FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'workspace_id' AND NOT a.attisdropped
	  WHERE c.relkind IN ('r', 'p') AND c.relnamespace = 'public'::regnamespace`)
}
