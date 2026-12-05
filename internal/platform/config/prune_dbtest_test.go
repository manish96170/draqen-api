//go:build dbtest

package config_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	putVersion = `INSERT INTO config_versions (id, workspace_id, domain, subject_id, version, snapshot, source, checksum, published_at) VALUES ($1, $2, 'workflow', $3, $4, '{}', 'import', 'x', $5)`
	putDraft   = `INSERT INTO config_drafts (id, workspace_id, domain, subject_id, document, status, published_version_id, created_by_id, updated_by_id) VALUES ($1, $2, 'workflow', $3, '{}', 'published', $4, $5, $5)`
)

func (r *rig) seed(t *testing.T, ws, subject uuid.UUID, versions int, at func(n int) time.Time) (ids []uuid.UUID) {
	t.Helper()
	err := r.tx(ws, func(ctx context.Context, tx db.Tx) error {
		for n := 1; n <= versions; n++ {
			id := uuid.New()
			ids = append(ids, id)
			if _, err := tx.Exec(ctx, putVersion, id, ws, subject, n, at(n)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

// Keep the last 50 per subject and everything younger than 12 months; drafts that point at a pruned version go first; the newest stays; the
// other workspace and the other subject are untouched.
func TestPruneKeepsFiftyAndTwelveMonths(t *testing.T) {
	r := newRig(t, nil)
	old := t0.AddDate(-2, 0, 0)
	other := uuid.New()
	ids := r.seed(t, wsA, subj.ID, 60, func(n int) time.Time { return old.Add(time.Duration(n) * time.Hour) })
	r.seed(t, wsA, other, 3, func(n int) time.Time { return old })
	r.seed(t, wsB, subj.ID, 60, func(n int) time.Time { return old })
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, putDraft, uuid.New(), wsA, subj.ID, ids[0], admin)
		return err
	})
	var res config.PruneResult
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) {
		res, err = config.Prune(ctx, tx)
		return err
	})
	if res.Versions != 10 || res.Drafts != 1 {
		t.Errorf("pruned %+v, want 10 versions and the 1 draft that pointed at one", res)
	}
	if got := r.scalar(t, wsA, `SELECT min(version) || '-' || max(version) || ' ' || count(*) FROM config_versions WHERE subject_id = $1`, subj.ID); got != "11-60 50" {
		t.Errorf("subject keeps %q, want versions 11-60 (50)", got)
	}
	if got := r.scalar(t, wsA, `SELECT count(*)::text FROM config_versions WHERE subject_id = $1`, other); got != "3" {
		t.Errorf("a subject with fewer than 50 versions lost some: %s", got)
	}
	if got := r.scalar(t, wsB, `SELECT count(*)::text FROM config_versions`); got != "60" {
		t.Errorf("the other workspace has %s versions, want 60", got)
	}
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		res, err := config.Prune(ctx, tx)
		if res.Versions != 0 || err != nil {
			t.Errorf("a second prune: %+v %v", res, err)
		}
		return err
	})
}

func TestPruneKeepsAnythingYoungerThanTwelveMonths(t *testing.T) {
	r := newRig(t, nil)
	r.seed(t, wsA, subj.ID, 70, func(n int) time.Time { return t0.AddDate(0, -11, 0).Add(time.Duration(n) * time.Minute) })
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		res, err := config.Prune(ctx, tx)
		if res.Versions != 0 || err != nil {
			t.Errorf("prune of recent versions: %+v %v", res, err)
		}
		return err
	})
	r.clk.Advance(2 * 31 * 24 * time.Hour)
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		res, err := config.Prune(ctx, tx)
		if res.Versions != 20 || err != nil {
			t.Errorf("prune after they aged past 12 months: %+v %v", res, err)
		}
		return err
	})
}
