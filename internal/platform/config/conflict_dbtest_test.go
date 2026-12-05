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

const insertLiveVersion = `INSERT INTO config_versions (id, workspace_id, domain, subject_id, version, snapshot, source, checksum) VALUES ($1, $2, 'workflow', $3, $4, $5::jsonb, 'import', 'x')`

// movedBase leaves an open draft (base 1) under a live version 2 that changed /a (as the draft did) and /c (the draft did not).
func movedBase(t *testing.T, r *rig) (d config.Draft) {
	t.Helper()
	r.dom.live = json.RawMessage(`{"a":1,"b":{"x":1,"y":1},"c":1}`)
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		_, err := execV(ctx, tx, uuid.New(), 1, r.dom.live)
		return err
	})
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) {
		d, err = r.eng.Open(ctx, tx, subj, admin)
		if err == nil {
			d, err = r.eng.Save(ctx, tx, d.ID, json.RawMessage(`{"a":3,"b":{"x":9,"y":1},"c":1}`), d.Version, admin)
		}
		return err
	})
	live2 := json.RawMessage(`{"a":2,"b":{"x":1,"y":1},"c":7}`)
	r.must(t, func(ctx context.Context, tx db.Tx) error { _, err := execV(ctx, tx, uuid.New(), 2, live2); return err })
	r.dom.live = live2
	return d
}

// someone else moves the live version under an open draft: publish answers conflicted, the rebase merges by pointer.
func TestBaseVersionConflictThenThreeWayRebase(t *testing.T) {
	r := newRig(t, nil)
	d := movedBase(t, r)

	// a moved base is an outcome, not an error: the caller commits and the status stays
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		v, err := r.eng.Publish(ctx, tx, d.ID, "", admin)
		if err != nil || v.Outcome != config.OutcomeConflicted {
			t.Errorf("publish over a moved base: %+v %v", v, err)
		}
		return err
	})
	if got := r.scalar(t, wsA, `SELECT status FROM config_drafts WHERE id = $1`, d.ID); got != "conflicted" {
		t.Fatalf("status %q, want conflicted", got)
	}
	if got := r.scalar(t, wsA, `SELECT (SELECT count(*) FROM config_versions WHERE version = 3) || ' ' || workflow_epoch FROM config_epochs`); got != "0 1" || len(r.outboxOf(t, wsA, "config_version.published")) != 0 {
		t.Errorf("version, epoch and event counts after a conflicted publish: %q", got)
	}
	var cs []config.Conflict
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) {
		d, cs, err = r.eng.Rebase(ctx, tx, d.ID)
		return err
	})
	if len(cs) != 1 || cs[0].Pointer != "/a" {
		t.Errorf("conflicts %+v, want only /a (both sides changed it)", cs)
	}
	var doc map[string]any
	_ = json.Unmarshal(d.Document, &doc)
	b := doc["b"].(map[string]any)
	if d.BaseVersion != 2 || d.Status != "conflicted" || doc["a"].(float64) != 3 || b["x"].(float64) != 9 || doc["c"].(float64) != 7 {
		t.Errorf("rebased draft %+v %s", d, d.Document)
	}
	// with conflicts the draft is not publishable and cannot be rebased away; only Resolve opens it
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		if _, err := r.eng.Publish(ctx, tx, d.ID, "", admin); !errors.Is(err, config.ErrDraftNotOpen) {
			t.Errorf("publish of a draft with unresolved conflicts: %v", err)
		}
		if _, _, err := r.eng.Rebase(ctx, tx, d.ID); !errors.Is(err, config.ErrUnresolved) {
			t.Errorf("a second rebase must not clear the conflicts: %v", err)
		}
		return nil
	})
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		if _, err := r.eng.Resolve(ctx, tx, d.ID, admin); err != nil {
			return err
		}
		v, err := r.eng.Publish(ctx, tx, d.ID, "", admin)
		if v.Number != 3 || v.Outcome != config.OutcomePublished {
			t.Errorf("publish after the resolve: %+v %v", v, err)
		}
		return err
	})
}

// A conflicted draft whose base is still behind cannot be resolved, only rebased.
func TestResolveNeedsTheLiveBase(t *testing.T) {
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
		if _, err := r.eng.Resolve(ctx, tx, d.ID, admin); !errors.Is(err, config.ErrBaseConflict) {
			t.Errorf("resolve with a stale base: %v", err)
		}
		return nil
	})
}

// The base snapshot is gone (pruned): nothing is merged, the draft stays whole, every difference is a conflict.
func TestRebaseWithoutTheBaseSnapshotIsConservative(t *testing.T) {
	r := newRig(t, nil)
	r.dom.live = json.RawMessage(`{"a":1,"live_only":1}`)
	var d config.Draft
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) {
		if d, err = r.eng.Open(ctx, tx, subj, admin); err == nil {
			d, err = r.eng.Save(ctx, tx, d.ID, json.RawMessage(`{"a":2,"draft_only":1}`), d.Version, admin)
		}
		return err
	})
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		_, err := execV(ctx, tx, uuid.New(), 5, r.dom.live)
		return err
	})
	var cs []config.Conflict
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) { d, cs, err = r.eng.Rebase(ctx, tx, d.ID); return err })
	got := map[string]bool{}
	for _, c := range cs {
		got[c.Pointer] = true
	}
	if !got["/a"] || !got["/live_only"] || !got["/draft_only"] || len(got) != 3 || !jsonEq(d.Document, `{"a":2,"draft_only":1}`) || d.Status != "conflicted" {
		t.Errorf("conflicts %v, draft %s %s", got, d.Document, d.Status)
	}
}

func execV(ctx context.Context, tx db.Tx, id uuid.UUID, n int, snap json.RawMessage) (int64, error) {
	tag, err := tx.Exec(ctx, insertLiveVersion, id, wsA, subj.ID, n, []byte(snap))
	return tag.RowsAffected(), err
}
