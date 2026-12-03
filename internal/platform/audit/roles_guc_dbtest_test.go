//go:build dbtest

package audit_test

import (
	"context"
	"testing"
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
