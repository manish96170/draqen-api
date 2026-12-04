//go:build dbtest

package settings_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

// R2 hypothesis 2: a read-only repeatable-read snapshot older than a committed write must not publish its stale rows to the shared cache.
func TestOldSnapshotDoesNotPoisonTheCache(t *testing.T) {
	r := newRig(t, nil)
	const k = "comments.allow_threads"
	err := r.dbh.WithTx(r.ctx(wsA), db.TxOptions{ReadOnly: true, Isolation: pgx.RepeatableRead}, func(ctx context.Context, tx db.Tx) error {
		if err := r.set(wsA, k, `false`); err != nil { // commits after this transaction's snapshot and bumps the epoch
			return err
		}
		res, err := r.eng.Resolve(ctx, tx, wsA, k, settings.Context{})
		if err != nil || string(res.Value) != "true" {
			t.Errorf("the snapshot itself still sees the old value: %+v %v", res, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := r.read(wsA, k, settings.Context{}); err != nil || string(res.Value) != "false" {
		t.Fatalf("a later read must see the committed value, not the snapshot's: %+v %v", res, err)
	}
}

// R2 hypothesis 3: nested and partial savepoint rollbacks never commit an event for a lost write.
func TestNestedSavepointPatterns(t *testing.T) {
	r := newRig(t, nil)
	const k, k2 = "comments.allow_edit_window_minutes", "issues.max_sub_issue_depth"
	cases := map[string]struct {
		fn      func(ctx context.Context, tx db.Tx) error
		refused bool
	}{
		"inner rolled back, outer released": {refused: true, fn: func(ctx context.Context, tx db.Tx) error {
			sp1, _ := tx.Raw().Begin(ctx)
			if err := r.setIn(ctx, tx, k, `10`); err != nil {
				return err
			}
			sp2, _ := sp1.Begin(ctx)
			if err := r.setIn(ctx, tx, k, `20`); err != nil {
				return err
			}
			if err := sp2.Rollback(ctx); err != nil {
				return err
			}
			return sp1.Commit(ctx)
		}},
		"another row rolled back": {refused: true, fn: func(ctx context.Context, tx db.Tx) error {
			if err := r.setIn(ctx, tx, k, `10`); err != nil {
				return err
			}
			sp, _ := tx.Raw().Begin(ctx)
			if err := r.setIn(ctx, tx, k2, `3`); err != nil {
				return err
			}
			return sp.Rollback(ctx)
		}},
		"outer rolled back entirely": {refused: false, fn: func(ctx context.Context, tx db.Tx) error {
			sp, _ := tx.Raw().Begin(ctx)
			if err := r.setIn(ctx, tx, k, `10`); err != nil {
				return err
			}
			if err := sp.Rollback(ctx); err != nil {
				return err
			}
			return errRollback
		}},
	}
	for name, c := range cases {
		err := r.tx(wsA, c.fn)
		if c.refused && err == nil || !c.refused && err != errRollback {
			t.Errorf("%s: err = %v", name, err)
		}
		if n := r.rows(t); n != 0 {
			t.Errorf("%s: rows = %d", name, n)
		}
	}
	if n := len(r.outboxOf(t, wsA, "setting.updated")); n != 0 {
		t.Fatalf("events = %d", n)
	}
}
