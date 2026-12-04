//go:build dbtest

package audit_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// Under every GUC state (unset, empty, own, foreign) a tenant sees only its own anchors; the forged own-workspace context is no stronger than
// ws_isolation (the sealer and the anchor writer are no definer functions: they bind no context to forge).
func TestAnchorRowsUnderEveryGUCState(t *testing.T) {
	r := newRig(t)
	a, _ := r.anchored(t, 2, 0)
	b, _ := r.anchored(t, 2, 0)
	ctx := context.Background()
	for _, tc := range []struct {
		name, set string
		want      [2]int64 // anchors of a, of b
	}{{"unset", ``, [2]int64{0, 0}}, {"empty", `SELECT set_config('app.workspace_id', '', true)`, [2]int64{0, 0}},
		{"a", `SELECT set_config('app.workspace_id', '` + a.String() + `', true)`, [2]int64{1, 0}}, {"b", `SELECT set_config('app.workspace_id', '` + b.String() + `', true)`, [2]int64{0, 1}}} {
		tx, err := r.e.app.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if tc.set != "" {
			if _, err := tx.Exec(ctx, tc.set); err != nil {
				t.Fatal(err)
			}
		}
		var na, nb int64
		err = tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE workspace_id = $1), count(*) FILTER (WHERE workspace_id = $2) FROM audit_anchors WHERE workspace_id IN ($1, $2)`, a, b).Scan(&na, &nb)
		_ = tx.Rollback(ctx)
		if err != nil || [2]int64{na, nb} != tc.want {
			t.Errorf("%s: %d,%d err=%v want %v", tc.name, na, nb, err, tc.want)
		}
	}
}

// The system role does not depend on the GUC (its policies are `true`, pinned by the security suite): under every state it sees the same chain rows,
// so no definer function or bug guard here is bound to a context a session could forge.
func TestSystemRoleIgnoresTheContextSetting(t *testing.T) {
	r := newRig(t)
	ws, _ := r.anchored(t, 3, 0)
	other := uuid.New()
	ctx := context.Background()
	for _, set := range []string{``, `SELECT set_config('app.workspace_id', '', false)`, `SELECT set_config('app.workspace_id', '` + ws.String() + `', false)`, `SELECT set_config('app.workspace_id', '` + other.String() + `', false)`} {
		c := r.e.sysConn(t)
		if set != "" {
			if _, err := c.Exec(ctx, set); err != nil {
				t.Fatal(err)
			}
		}
		var rows, anchors, heads int64
		if err := c.QueryRow(ctx, `SELECT (SELECT count(*) FROM audit_log WHERE workspace_id = $1), (SELECT count(*) FROM audit_anchors WHERE workspace_id = $1), (SELECT count(*) FROM audit_chain_heads WHERE workspace_id = $1)`, ws).Scan(&rows, &anchors, &heads); err != nil || rows != 3 || anchors != 1 || heads != 1 {
			t.Fatalf("state %q: %d rows, %d anchors, %d heads: %v", set, rows, anchors, heads, err)
		}
	}
}
