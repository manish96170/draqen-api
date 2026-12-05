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

// someone else moves the live version under an open draft: publish answers conflicted, the rebase merges by pointer.
func TestBaseVersionConflictThenThreeWayRebase(t *testing.T) {
	r := newRig(t, nil)
	r.dom.live = json.RawMessage(`{"a":1,"b":{"x":1,"y":1},"c":1}`)
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		_, err := execV(ctx, tx, uuid.New(), 1, r.dom.live)
		return err
	})
	var d config.Draft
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

	// the caller commits despite the conflict: the status stays 'conflicted'
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		_, err := r.eng.Publish(ctx, tx, d.ID, "", admin)
		if !errors.Is(err, config.ErrBaseConflict) {
			t.Errorf("publish over a moved base: %v", err)
		}
		return nil
	})
	if got := r.scalar(t, wsA, `SELECT status FROM config_drafts WHERE id = $1`, d.ID); got != "conflicted" {
		t.Fatalf("status %q, want conflicted", got)
	}
	if got := r.scalar(t, wsA, `SELECT count(*)::text FROM config_versions WHERE version = 3`); got != "0" {
		t.Errorf("a conflicted publish wrote a version")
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
	if d.BaseVersion != 2 || d.Status != "open" || doc["a"].(float64) != 3 || b["x"].(float64) != 9 || doc["c"].(float64) != 7 {
		t.Errorf("rebased draft %+v %s", d, d.Document)
	}
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		v, err := r.eng.Publish(ctx, tx, d.ID, "", admin)
		if v.Number != 3 {
			t.Errorf("publish after the rebase: %+v %v", v, err)
		}
		return err
	})
}

func execV(ctx context.Context, tx db.Tx, id uuid.UUID, n int, snap json.RawMessage) (int64, error) {
	tag, err := tx.Exec(ctx, insertLiveVersion, id, wsA, subj.ID, n, []byte(snap))
	return tag.RowsAffected(), err
}
