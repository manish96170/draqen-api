// kb:authoring

package scopes

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// mergePage locks and returns the ids (and the target ids) of the next source rows after the cursor.
func mergePage(ctx context.Context, q db.Querier, ws, source, after uuid.UUID, n int) (ids, targets []uuid.UUID, err error) {
	rows, err := q.Query(ctx, sqlMergePage, ws, source, after, n)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, target uuid.UUID
		if err = rows.Scan(&id, &target); err != nil {
			return nil, nil, err
		}
		ids, targets = append(ids, id), append(targets, target)
	}
	return ids, targets, rows.Err()
}

// mergeApply drops the rows of ids whose target already has a row of the target customer, then moves the rest; it returns both counts.
func mergeApply(ctx context.Context, q db.Querier, ws, source, target uuid.UUID, ids, targets []uuid.UUID) (dropped, moved int, err error) {
	if err = lockTargetRows(ctx, q, ws, target, targets); err != nil {
		return 0, 0, err
	}
	d, err := q.Exec(ctx, sqlMergeDrop, ws, ids, source, target)
	if err != nil {
		return 0, 0, err
	}
	m, err := q.Exec(ctx, sqlMergeMove, ws, ids, source, target)
	if err != nil {
		return 0, 0, err
	}
	return int(d.RowsAffected()), int(m.RowsAffected()), nil
}

func lockTargetRows(ctx context.Context, q db.Querier, ws, target uuid.UUID, targets []uuid.UUID) error {
	lock, err := q.Query(ctx, sqlMergeLock, ws, target, targets)
	if err != nil {
		return err
	}
	defer lock.Close()
	for lock.Next() {
	}
	return lock.Err()
}
