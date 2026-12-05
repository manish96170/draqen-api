package config

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	// KeepVersions and KeepMonths are the retention of 03 3.33: the last 50 versions of a subject and everything younger than 12 months.
	KeepVersions = 50
	KeepMonths   = 12
	pruneBatch   = 500
	prunePasses  = 20

	// A version is kept when an open, publishing or conflicted draft still starts from it (the rebase needs its snapshot).
	doomedSQL = `SELECT id FROM (SELECT id, workspace_id, domain, subject_id, version, published_at, row_number() OVER (PARTITION BY domain, subject_id ORDER BY version DESC) AS rn
 FROM config_versions WHERE workspace_id = $1) r WHERE rn > $2 AND published_at < $3
 AND NOT EXISTS (SELECT 1 FROM config_drafts d WHERE d.workspace_id = r.workspace_id AND d.domain = r.domain AND d.subject_id IS NOT DISTINCT FROM r.subject_id
  AND d.base_version = r.version AND d.status IN ('open', 'publishing', 'conflicted'))
 ORDER BY published_at LIMIT $4`
	purgeDraftsSQL   = `DELETE FROM config_drafts WHERE workspace_id = $1 AND published_version_id = ANY($2)`
	pruneVersionsSQL = `DELETE FROM config_versions WHERE workspace_id = $1 AND id = ANY($2)`
)

// PruneResult counts what one Prune removed; Drafts are the closed drafts that still pointed at a pruned version.
type PruneResult struct{ Versions, Drafts int }

// Prune removes the versions of the transaction's workspace that are neither among the last KeepVersions of their subject nor younger than
// KeepMonths calendar months (the job config.prune_versions, daily). The foreign key from drafts to versions is NO ACTION, so the published drafts that point at a
// version go first; the newest version of a subject is never pruned. It works in batches and stops when a pass finds nothing.
func Prune(ctx context.Context, tx db.Tx) (PruneResult, error) {
	var res PruneResult
	ws, err := workspaceOf(ctx)
	if err != nil {
		return res, err
	}
	cutoff := clock.From(ctx).Now().UTC().AddDate(0, -KeepMonths, 0)
	for range prunePasses {
		doomed, err := doomedIDs(ctx, tx, ws, cutoff)
		if err != nil || len(doomed) == 0 {
			return res, err
		}
		dt, err := execSQL(ctx, tx, purgeDraftsSQL, ws, doomed)
		if err != nil {
			return res, err
		}
		vt, err := execSQL(ctx, tx, pruneVersionsSQL, ws, doomed)
		if err != nil {
			return res, err
		}
		res.Drafts += int(dt.RowsAffected())
		res.Versions += int(vt.RowsAffected())
		if len(doomed) < pruneBatch {
			break
		}
	}
	return res, nil
}

func doomedIDs(ctx context.Context, tx db.Tx, ws uuid.UUID, cutoff time.Time) ([]uuid.UUID, error) {
	rows, done, err := queryRows(ctx, tx, doomedSQL, ws, KeepVersions, cutoff, pruneBatch)
	if err != nil {
		return nil, err
	}
	defer done()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
