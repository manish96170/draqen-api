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

// A draft behind the live version (conflicted by a publish) has nothing to resolve: it is rebased.
func TestResolveNeedsUnresolvedConflicts(t *testing.T) {
	r := newRig(t, nil)
	var d config.Draft
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) { d, err = r.eng.Open(ctx, tx, subj, admin); return err })
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		_, err := execV(ctx, tx, uuid.New(), 1, json.RawMessage(`{}`))
		return err
	})
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		if v, err := r.eng.Publish(ctx, tx, d.ID, "", admin); err != nil || v.Outcome != config.OutcomeConflicted {
			t.Errorf("publish: %+v %v", v, err)
		}
		return nil
	})
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		if _, err := r.eng.Resolve(ctx, tx, d.ID, d.ConflictToken, admin); !errors.Is(err, config.ErrNotUnresolved) {
			t.Errorf("resolve without conflicts: %v", err)
		}
		return nil
	})
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		got, cs, err := r.eng.Rebase(ctx, tx, d.ID)
		if err != nil || len(cs) != 0 || got.Status != "open" || got.BaseVersion != 1 {
			t.Errorf("rebase of a merely stale draft: %+v %v %v", got, cs, err)
		}
		return err
	})
}

// Unresolved conflicts survive: a later rebase is refused even when live moved again, Save and Validate keep the mark, and Resolve after live moved
// again clears it but leaves the draft conflicted and behind, so the next Rebase merges against the new live version (and marks again if it conflicts).
func TestUnresolvedConflictsSurviveLaterRebases(t *testing.T) {
	r := newRig(t, nil)
	d := movedBase(t, r)
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		_, err := r.eng.Publish(ctx, tx, d.ID, "", admin)
		return err
	})
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) {
		var cs []config.Conflict
		if d, cs, err = r.eng.Rebase(ctx, tx, d.ID); len(cs) != 1 {
			t.Errorf("conflicts %v", cs)
		}
		return err
	})
	live3 := json.RawMessage(`{"a":2,"b":{"x":1,"y":1},"c":8,"d":1}`)
	r.must(t, func(ctx context.Context, tx db.Tx) error { _, err := execV(ctx, tx, uuid.New(), 3, live3); return err })
	r.dom.live = live3
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) {
		if _, _, err := r.eng.Rebase(ctx, tx, d.ID); !errors.Is(err, config.ErrUnresolved) {
			t.Errorf("rebase after live moved again: %v", err)
		}
		if d, err = r.eng.Save(ctx, tx, d.ID, json.RawMessage(`{"a":3,"b":{"x":9,"y":1},"c":7}`), d.Version, admin); err != nil {
			return err
		}
		if _, err = r.eng.Validate(ctx, tx, d.ID); err != nil {
			return err
		}
		if _, _, err := r.eng.Rebase(ctx, tx, d.ID); !errors.Is(err, config.ErrUnresolved) {
			t.Errorf("save and validate must keep the mark: %v", err)
		}
		return nil
	})
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		got, err := r.eng.Resolve(ctx, tx, d.ID, d.ConflictToken, admin)
		if err != nil || got.Status != "conflicted" || got.BaseVersion != 2 {
			t.Errorf("resolve while live is ahead: %+v %v", got, err)
		}
		if _, err := r.eng.Publish(ctx, tx, d.ID, "", admin); !errors.Is(err, config.ErrDraftNotOpen) {
			t.Errorf("publish while behind: %v", err)
		}
		return nil
	})
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		got, cs, err := r.eng.Rebase(ctx, tx, d.ID)
		if err != nil || got.BaseVersion != 3 || got.Status != "open" || len(cs) != 0 || !jsonEq(got.Document, `{"a":3,"b":{"x":9,"y":1},"c":8,"d":1}`) {
			t.Errorf("rebase after the resolve merges against version 3 (live-only c and d come in, no new conflict): %+v %v %v", got, cs, err)
		}
		return err
	})
}
