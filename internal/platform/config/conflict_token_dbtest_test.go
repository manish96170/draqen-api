//go:build dbtest

package config_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// The conflict set has an identity: an acknowledgement of set A cannot clear the newer set B that a later rebase made.
func TestStaleResolveCannotClearANewerConflict(t *testing.T) {
	r := newRig(t, nil)
	d := movedBase(t, r)
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		_, err := r.eng.Publish(ctx, tx, d.ID, "", admin)
		return err
	})
	var a config.Draft
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) { a, _, err = r.eng.Rebase(ctx, tx, d.ID); return err })
	if a.ConflictToken == uuid.Nil || len(a.Conflicts) != 1 {
		t.Fatalf("rebase gave no token: %+v", a)
	}
	r.checkReload(t, d, a)
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		if got, err := r.eng.Resolve(ctx, tx, d.ID, a.ConflictToken, admin); err != nil || got.Status != "open" || got.ConflictToken != uuid.Nil {
			t.Errorf("resolve of A: %+v %v", got, err)
		}
		return nil
	})
	if got := r.scalar(t, wsA, `SELECT (validated_at IS NULL)::text FROM config_drafts WHERE id = $1`, d.ID); got != "true" {
		t.Errorf("Resolve must clear validated_at: %s", got)
	}
	live3 := json.RawMessage(`{"a":9,"b":{"x":1,"y":1},"c":7}`)
	r.must(t, func(ctx context.Context, tx db.Tx) error { _, err := execV(ctx, tx, uuid.New(), 3, live3); return err })
	r.dom.live = live3
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		if v, err := r.eng.Publish(ctx, tx, d.ID, "", admin); err != nil || v.Outcome != config.OutcomeConflicted {
			t.Errorf("publish behind: %+v %v", v, err)
		}
		return nil
	})
	var b config.Draft
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) { b, _, err = r.eng.Rebase(ctx, tx, d.ID); return err })
	if b.ConflictToken == uuid.Nil || b.ConflictToken == a.ConflictToken {
		t.Fatalf("conflict set B needs its own token: %v %v", a.ConflictToken, b.ConflictToken)
	}
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		if _, err := r.eng.Resolve(ctx, tx, d.ID, a.ConflictToken, admin); !errors.Is(err, config.ErrStaleConflict) {
			t.Errorf("stale resolve of A: %v", err)
		}
		return nil
	})
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		if _, err := r.eng.Publish(ctx, tx, d.ID, "", admin); !errors.Is(err, config.ErrDraftNotOpen) {
			t.Errorf("publish after a stale resolve: %v", err)
		}
		got, err := r.eng.Resolve(ctx, tx, d.ID, b.ConflictToken, admin)
		if err != nil || got.Status != "open" {
			t.Errorf("resolve of B: %+v %v", got, err)
		}
		return err
	})
}

// checkReload: a reload through Open returns the same token and pointers, and a Validate on the marked draft leaves validated_at set to clear later.
func (r *rig) checkReload(t *testing.T, d, a config.Draft) {
	t.Helper()
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		got, err := r.eng.Open(ctx, tx, subj, admin)
		if err != nil || got.ConflictToken != a.ConflictToken || len(got.Conflicts) != 1 || got.Conflicts[0].Pointer != "/a" {
			t.Errorf("reloaded conflicts: %+v %v", got, err)
		}
		_, err = r.eng.Validate(ctx, tx, d.ID)
		return err
	})
}
