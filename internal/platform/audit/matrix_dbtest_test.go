//go:build dbtest

package audit_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type queryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func loadSeed(t *testing.T, q queryer) []seed {
	t.Helper()
	rows, err := q.Query(context.Background(), `SELECT key, default_days, min_days, max_days, is_workspace_configurable, mechanism, class, plan_limit_key, supports_importance FROM retention_targets ORDER BY key`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []seed
	for rows.Next() {
		var s seed
		if err := rows.Scan(&s.key, &s.days, &s.min, &s.max, &s.configurable, &s.mechanism, &s.class, &s.planKey, &s.importance); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// The seeded retention_targets equal the typed matrix: every class, days, bounds, mode, tier, plan key and importance flag, both ways, and exactly the
// seven keys of B55-5 are workspace-configurable.
func TestRetentionMatrixEqualsTheSeed(t *testing.T) {
	r := newRig(t)
	got := loadSeed(t, r.e.admin)
	if d := matrixDiff(got); len(d) != 0 {
		t.Fatalf("%d differences:\n%s", len(d), strings.Join(d, "\n"))
	}
	for _, tb := range []string{"retention_targets", "setting_defs", "feature_registry"} {
		var n int
		if err := r.e.admin.QueryRow(context.Background(), `SELECT count(*) FROM `+tb+` WHERE key = ANY($1)`, absent).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s holds a removed key (audit.payload_days, webhook_payload_days): %d %v", tb, n, err)
		}
	}
}

// Real mutations of the seeded table, each rolled back, must make the comparison fail: a class added without an entry, a class removed, the configurable
// set changed in either direction, a changed number.
func TestRetentionMatrixFailsOnMutatedSeed(t *testing.T) {
	r := newRig(t)
	for name, sql := range map[string]string{
		"class added":                `INSERT INTO retention_targets (key, owner_domain, min_days, max_days, is_workspace_configurable, mechanism) VALUES ('new.class', '06', 0, 0, false, 'batch_delete')`,
		"configurable class added":   `INSERT INTO retention_targets (key, owner_domain, min_days, max_days, is_workspace_configurable, mechanism) VALUES ('audit.payload_days', '06', 1, 9, true, 'batch_delete')`,
		"class removed":              `DELETE FROM retention_targets WHERE key = 'sync_log'`,
		"payloads configurable":      `UPDATE retention_targets SET is_workspace_configurable = true WHERE key = 'audit_payloads'`,
		"audit_log fixed":            `UPDATE retention_targets SET is_workspace_configurable = false WHERE key = 'audit_log'`,
		"other becomes configurable": `UPDATE retention_targets SET is_workspace_configurable = true, min_days = 1, max_days = 400 WHERE key = 'export_files'`,
		"days changed":               `UPDATE retention_targets SET default_days = 60, min_days = 60, max_days = 60 WHERE key = 'sync_errors'`,
		"tier changed":               `UPDATE retention_targets SET class = 'L' WHERE key = 'change_log'`,
		"plan key dropped":           `UPDATE retention_targets SET plan_limit_key = NULL WHERE key = 'audit_payloads'`,
	} {
		ctx := context.Background()
		tx, err := r.e.admin.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, sql); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if d := matrixDiff(loadSeed(t, tx)); len(d) == 0 {
			t.Errorf("%s: the matrix accepted a changed registry", name)
		}
		_ = tx.Rollback(ctx)
	}
	if d := matrixDiff(loadSeed(t, r.e.admin)); len(d) != 0 {
		t.Fatalf("a mutation leaked: %v", d)
	}
}

// A workspace can set a retention policy for audit_log inside its bounds only, and none for audit_payloads, which has no setting of its own.
func TestAuditPayloadsHasNoPolicyOfItsOwn(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	for _, tc := range []struct {
		target string
		days   int
		state  string
	}{{"audit_log", 400, ""}, {"audit_log", 29, "23514"}, {"audit_log", 2556, "23514"}, {"audit_payloads", 400, "23503"}} {
		tx, err := r.e.app.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		ws := uuid.New()
		if _, err := tx.Exec(ctx, `SELECT app.set_context($1, $2, 'internal', 'user')`, ws, uuid.New()); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, `INSERT INTO retention_policies (id, workspace_id, target, retention_days) VALUES (gen_random_uuid(), $1, $2, $3)`, ws, tc.target, tc.days)
		if got := state(err); got != tc.state {
			t.Errorf("%s %d days: state %q (%v), want %q", tc.target, tc.days, got, err, tc.state)
		}
		_ = tx.Rollback(ctx)
	}
}
