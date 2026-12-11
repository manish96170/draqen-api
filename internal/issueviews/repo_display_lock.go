package issueviews

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// lockView re-checks, in the caller's write transaction, that the view is visible to the user and still in the authorized team. It
// share-locks the view row, so a soft delete or a team change waits for this transaction, and, for a view seen through shares, the
// granting share rows, so a concurrent revoke waits too. A revoke committed earlier is seen here and fails closed with
// ErrViewNotFound. Lock order is view row, then share rows, then the user's state row.
func lockView(ctx context.Context, q db.Querier, k Key, team uuid.UUID) error {
	var got *uuid.UUID
	var viaShare bool
	err := q.QueryRow(ctx, sqlViewLock, k.Workspace, k.View, k.User).Scan(&got, &viaShare)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrViewNotFound
	case err != nil:
		return err
	case (got == nil && team != uuid.Nil) || (got != nil && *got != team):
		return ErrViewNotFound
	case !viaShare:
		return nil
	}
	var share uuid.UUID
	err = q.QueryRow(ctx, sqlShareLock, k.Workspace, k.View, k.User).Scan(&share)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrViewNotFound
	}
	return err
}
