//go:build dbtest

package roles

import (
	"context"
	"os"
	"strings"
	"testing"
)

func eqPtr[T comparable](a, b *T) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func loadTargets(t *testing.T, e *env) map[string]retentionWant {
	t.Helper()
	rows, err := e.conn(t, "postgres", "draqen").Query(context.Background(), `SELECT key, owner_domain, default_days, min_days, max_days, is_workspace_configurable, mechanism, class, plan_limit_key, supports_importance FROM retention_targets`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]retentionWant{}
	for rows.Next() {
		var w retentionWant
		if err := rows.Scan(&w.key, &w.owner, &w.days, &w.min, &w.max, &w.configurable, &w.mechanism, &w.class, &w.planKey, &w.importance); err != nil {
			t.Fatal(err)
		}
		got[w.key] = w
	}
	return got
}

// F00-U110: the seeded registry equals the matrix typed in the oracle, row by row, with no extra and no missing key.
func TestRetentionSeedMatchesOracle(t *testing.T) {
	e := setup(t)
	got := loadTargets(t, e)
	if len(got) != len(retentionOracle) {
		t.Errorf("%d seeded keys, oracle has %d", len(got), len(retentionOracle))
	}
	for _, w := range retentionOracle {
		g, ok := got[w.key]
		if !ok {
			t.Errorf("key %s is not seeded", w.key)
			continue
		}
		if g.owner != w.owner || !eqPtr(g.days, w.days) || g.min != w.min || g.max != w.max || g.configurable != w.configurable ||
			g.mechanism != w.mechanism || !eqPtr(g.class, w.class) || !eqPtr(g.planKey, w.planKey) || g.importance != w.importance {
			t.Errorf("key %s: seeded %+v, want %+v", w.key, g, w)
		}
	}
}

// B55-5: exactly seven keys are workspace-configurable; no payload or webhook payload knob exists.
func TestRetentionConfigurableSet(t *testing.T) {
	e := setup(t)
	want := map[string]bool{"notifications_read": true, "audit_log": true, "deleted_items": true, "email_raw": true, "closed_issue_archive": true, "identity.access_reviews": true, "issue_events.detach": true}
	for k, w := range loadTargets(t, e) {
		if w.configurable != want[k] {
			t.Errorf("%s: configurable %v, want %v", k, w.configurable, want[k])
		}
		delete(want, k)
	}
	for k := range want {
		t.Errorf("configurable key %s is not seeded", k)
	}
	var n int
	if err := e.conn(t, "postgres", "draqen").QueryRow(context.Background(), `SELECT count(*) FROM retention_targets WHERE key IN ('audit.payload_days', 'webhook_payload_days')`).Scan(&n); err != nil || n != 0 {
		t.Errorf("payload day keys: %d %v", n, err)
	}
}

// The seed statement of the migration is idempotent: a rerun adds nothing and never overwrites a value an operator changed.
func TestRetentionSeedRerun(t *testing.T) {
	e := setup(t)
	if n := e.migrateUp(t); n != 0 {
		t.Fatalf("second migrate applied %d files", n)
	}
	b, err := os.ReadFile(root + "/db/migrations/platform/20260101000759_retention.sql")
	if err != nil {
		t.Fatal(err)
	}
	seed := string(b)[strings.Index(string(b), "INSERT INTO retention_targets"):]
	su := e.conn(t, "postgres", "draqen")
	ctx := context.Background()
	if _, err := su.Exec(ctx, `UPDATE retention_targets SET description = 'operator' WHERE key = 'outbox'`); err != nil {
		t.Fatal(err)
	}
	if _, err := su.Exec(ctx, seed); err != nil {
		t.Fatalf("rerun: %v", err)
	}
	var d string
	if err := su.QueryRow(ctx, `SELECT description FROM retention_targets WHERE key = 'outbox'`).Scan(&d); err != nil || d != "operator" {
		t.Errorf("description %q %v", d, err)
	}
	if got := loadTargets(t, e); len(got) != len(retentionOracle) {
		t.Errorf("%d keys after rerun", len(got))
	}
}
