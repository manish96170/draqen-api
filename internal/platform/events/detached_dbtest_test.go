//go:build dbtest

package events

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Runs on the stand-in schema of pg_dbtest_test.go (the U80 tables are not on main yet); re-run on the real schema once U80 merges.
func TestPGDetachedStoredOnceWhenCallerRollsBack(t *testing.T) {
	resetDedupe(t)
	admin, dsn := startPG(t)
	d := openDB(t, dsn)
	ctx := actorCtx(ws1)
	e := evt("issue.created", newID())
	e.Change = &ChangeSpec{EntityType: "Issue", Action: "create"}
	boom := errors.New("business rule")
	err := d.WithTx(ctx, db.TxOptions{}, func(c context.Context, _ db.Tx) error {
		if err := EmitDetached(c, d, e); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = EmitDetached(ctx, d, e) }()
	}
	wg.Wait()
	var n, ch, syncs int
	_ = admin.QueryRow(ctx, "SELECT (SELECT count(*) FROM outbox), (SELECT count(*) FROM change_log), (SELECT last_sync_id FROM workspace_sync)").Scan(&n, &ch, &syncs)
	if n != 1 || ch != 1 || syncs != 1 {
		t.Fatalf("outbox=%d change_log=%d last_sync_id=%d", n, ch, syncs)
	}
}
