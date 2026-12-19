//go:build dbtest

package rebind_test

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

func TestPgReadsAndSwitch(t *testing.T) {
	r := newRig(t)
	ws, tm, ty := id("db:ws"), id("db:t"), id("db:ta")
	w1, w2, s1a, s1b, s2a := id("db:w1"), id("db:w2"), id("db:s1a"), id("db:s1b"), id("db:s2a")
	r.exec(t, `ALTER TABLE issues DISABLE TRIGGER issues_status_guard`)
	r.issues(t, s1a.String(), "unstarted", 1, 3)
	r.issues(t, s1b.String(), "started", 10, 2)
	r.issues(t, s2a.String(), "unstarted", 20, 1)
	r.exec(t, `ALTER TABLE issues ENABLE TRIGGER issues_status_guard`)
	err := r.h.WithTx(r.ctx(), db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		sts, err := rebind.PgStatuses{}.Statuses(ctx, tx, ws, w2)
		if err != nil || len(sts) != 2 || !sts[0].IsDefault || sts[0].ID != s2a {
			t.Errorf("statuses %+v %v", sts, err)
		}
		used, err := rebind.PgBatches{}.Used(ctx, tx, ws, tm, ty, w2)
		if err != nil || len(used) != 2 {
			t.Fatalf("used %+v %v (issues already in the new workflow are not listed)", used, err)
		}
		counts := map[string]int{}
		for _, u := range used {
			counts[u.StatusID.String()] = u.Count
		}
		if counts[s1a.String()] != 3 || counts[s1b.String()] != 2 {
			t.Errorf("counts %v", counts)
		}
		b, err := rebind.PgBatches{}.NextBatch(ctx, tx, ws, tm, ty, w2, 4)
		if err != nil || len(b) != 4 {
			t.Errorf("batch %d %v: limit and filter", len(b), err)
		}
		if _, _, err = (rebind.PgSwitch{}).Switch(ctx, tx, ws, tm, ty, id("db:other"), w2); err == nil {
			t.Error("a binding that is neither from nor to must be refused")
		}
		got, switched, err := rebind.PgSwitch{}.Switch(ctx, tx, ws, tm, ty, w1, w2)
		if err != nil || !switched || got.WorkflowID != w2 || got.Version != 2 {
			t.Errorf("switch %+v %v %v", got, switched, err)
		}
		if _, switched, err = (rebind.PgSwitch{}).Switch(ctx, tx, ws, tm, ty, w1, w2); err != nil || switched {
			t.Errorf("second switch must be a no-op: %v %v", switched, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
