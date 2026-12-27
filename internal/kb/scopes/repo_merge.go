// kb:authoring

package scopes

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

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

// mergeDestination resolves where the scopes of source go now: source must be merged away, target must be on its chain (a stale or redelivered
// event for a merge that was reverted or re-pointed finds none), and the destination is the last customer of the chain, the live one (B->C
// after A->B makes A's rows go to C, in either order of the two events). ok is false when nothing may move: source not merged, target not on the
// chain, a chain longer than 8 or cyclic, or the destination deleted (it receives nothing; the rows wait). The source row is locked FOR SHARE
// before the chain is read (customers row before scope rows; no other kb code locks a customers row), so an undo in flight waits for the rewrite
// and a rewrite after the undo sees "not merged". The chain stays inside the workspace (every hop filters workspace_id).
func mergeDestination(ctx context.Context, q db.Querier, ws, source, target uuid.UUID) (dest uuid.UUID, ok bool, err error) {
	var one int
	if err = q.QueryRow(ctx, sqlMergeLockSource, ws, source).Scan(&one); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, false, nil
		}
		return uuid.Nil, false, err
	}
	rows, err := q.Query(ctx, sqlMergeChain, ws, source)
	if err != nil {
		return uuid.Nil, false, err
	}
	defer rows.Close()
	var last *uuid.UUID
	var gone bool
	n, onChain := 0, false
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id, &last, &gone); err != nil {
			return uuid.Nil, false, err
		}
		n++
		onChain = onChain || (n > 1 && id == target)
		dest = id
	}
	if err = rows.Err(); err != nil {
		return uuid.Nil, false, err
	}
	return dest, n > 1 && onChain && last == nil && !gone, nil
}

// sourceRemains reports whether a row of the source customer exists (a fresh statement snapshot).
func sourceRemains(ctx context.Context, q db.Querier, ws, source uuid.UUID) (b bool, err error) {
	err = q.QueryRow(ctx, sqlMergeAny, ws, source).Scan(&b)
	return b, err
}
