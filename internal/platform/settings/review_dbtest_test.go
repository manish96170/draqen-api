//go:build dbtest

package settings_test

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

func (r *rig) setIn(ctx context.Context, tx db.Tx, key settings.Key, v string) error {
	return r.eng.Set(ctx, tx, wsA, key, settings.Source{Scope: "workspace", ID: wsA}, []byte(v), admin)
}

func (r *rig) rows(t *testing.T) (n int) {
	t.Helper()
	if err := r.dbh.Read(r.ctx(wsA), func(ctx context.Context, q db.Querier) error {
		return q.QueryRow(ctx, `SELECT count(*) FROM settings WHERE workspace_id = $1`, wsA).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

// U20-01: a write undone by a rollback to a savepoint must not commit its event or epoch mark; the unit refuses the commit instead.
func TestSavepointRollbackOfASettingsWriteRefusesTheCommit(t *testing.T) {
	r := newRig(t, nil)
	const k = "comments.allow_threads"
	err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		sp, err := tx.Raw().Begin(ctx)
		if err != nil {
			return err
		}
		if err := r.setIn(ctx, tx, k, `false`); err != nil {
			return err
		}
		return sp.Rollback(ctx)
	})
	if err == nil {
		t.Fatal("the commit must be refused: the staged event describes a write that was rolled back")
	}
	if n := r.rows(t); n != 0 {
		t.Fatalf("rows = %d", n)
	}
	if n := len(r.outboxOf(t, wsA, "setting.updated")); n != 0 {
		t.Fatalf("events = %d", n)
	}
}

func TestSavepointsWithoutALostSettingsWriteCommit(t *testing.T) {
	r := newRig(t, nil)
	const k = "comments.allow_threads"
	if err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error { // rolled back savepoint with no settings write inside
		sp, err := tx.Raw().Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1`); err != nil {
			return err
		}
		if err := sp.Rollback(ctx); err != nil {
			return err
		}
		return r.setIn(ctx, tx, k, `false`)
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error { // released savepoint keeps the write
		sp, err := tx.Raw().Begin(ctx)
		if err != nil {
			return err
		}
		if err := r.setIn(ctx, tx, k, `true`); err != nil {
			return err
		}
		return sp.Commit(ctx)
	}); err != nil {
		t.Fatal(err)
	}
	if n := len(r.outboxOf(t, wsA, "setting.updated")); n != 2 {
		t.Fatalf("events = %d, want 2", n)
	}
	// two writes of one row in one transaction commit; the last one is what the row holds
	if err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		if err := r.setIn(ctx, tx, k, `false`); err != nil {
			return err
		}
		return r.setIn(ctx, tx, k, `true`)
	}); err != nil {
		t.Fatal(err)
	}
}

// a write rolled back to a savepoint is refused at commit even when a later write re-stores the same value.
func TestSavepointRollbackThenRewriteRefusesTheCommit(t *testing.T) {
	r := newRig(t, nil)
	const k = "comments.allow_threads"
	err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		if err := r.setIn(ctx, tx, k, `false`); err != nil {
			return err
		}
		sp, err := tx.Raw().Begin(ctx)
		if err != nil {
			return err
		}
		if err := r.setIn(ctx, tx, k, `true`); err != nil {
			return err
		}
		if err := sp.Rollback(ctx); err != nil {
			return err
		}
		return r.setIn(ctx, tx, k, `false`)
	})
	if err == nil || r.rows(t) != 0 || len(r.outboxOf(t, wsA, "setting.updated")) != 0 {
		t.Fatalf("the commit must be refused and leave nothing: err=%v", err)
	}
}

// U20-02 on the real database: adjacent integers beyond 2^53 are two writes.
func TestAdjacentLargeIntegersAreTwoWrites(t *testing.T) {
	r := newRig(t, nil)
	for _, v := range []string{`{"v":9007199254740992}`, `{"v":9007199254740993}`} {
		if err := r.set(wsA, "test.layout", v); err != nil {
			t.Fatal(err)
		}
	}
	res, err := r.read(wsA, "test.layout", settings.Context{})
	if err != nil || string(res.Value) != `{"v": 9007199254740993}` {
		t.Fatalf("stored %s %v", res.Value, err)
	}
	if n := len(r.outboxOf(t, wsA, "setting.updated")); n != 2 {
		t.Fatalf("events = %d", n)
	}
}

// the same row version staged twice (write, savepoint, write, rollback, different write) means a published event would describe the rolled back value.
func TestSavepointRollbackThenDifferentRewriteRefusesTheCommit(t *testing.T) {
	r := newRig(t, nil)
	const k = "comments.allow_edit_window_minutes"
	err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		if err := r.setIn(ctx, tx, k, `10`); err != nil {
			return err
		}
		sp, err := tx.Raw().Begin(ctx)
		if err != nil {
			return err
		}
		if err := r.setIn(ctx, tx, k, `20`); err != nil {
			return err
		}
		if err := sp.Rollback(ctx); err != nil {
			return err
		}
		return r.setIn(ctx, tx, k, `30`)
	})
	if err == nil || r.rows(t) != 0 || len(r.outboxOf(t, wsA, "setting.updated")) != 0 {
		t.Fatalf("the commit must be refused and leave nothing: err=%v", err)
	}
}
