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

const putOpenDraft = `INSERT INTO config_drafts (id, workspace_id, domain, subject_id, document, base_version, status, created_by_id, updated_by_id) VALUES ($1, $2, 'workflow', $3, '{}', $4, $5, $6, $6)`

// A version an open or conflicted draft still starts from is kept (the rebase needs its snapshot); a closed draft's base is not protected.
func TestPruneKeepsTheBaseOfAnActiveDraft(t *testing.T) {
	r := newRig(t, nil)
	old := t0.AddDate(-2, 0, 0)
	r.seed(t, wsA, subj.ID, 60, func(n int) time.Time { return old.Add(time.Duration(n) * time.Hour) })
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, putOpenDraft, uuid.New(), wsA, subj.ID, 3, "conflicted", admin)
		return err
	})
	r.must(t, func(ctx context.Context, tx db.Tx) error {
		res, err := config.Prune(ctx, tx)
		if err != nil || res.Versions != 9 {
			t.Errorf("pruned %+v %v, want 9 (versions 1 to 10 without 3)", res, err)
		}
		return err
	})
	if got := r.scalar(t, wsA, `SELECT string_agg(version::text, ',' ORDER BY version) FROM config_versions WHERE version <= 11`); got != "3,11" {
		t.Errorf("kept %q, want 3,11", got)
	}
}
