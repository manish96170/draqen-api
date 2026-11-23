package syncid

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// NextSyncID calls ops.next_sync_id(n) and returns the LAST id of the range; n=1 returns the sync_id; one call per bulk chunk.
// The workspace is read from the GUC app.workspace_id set by app.set_context and is never passed (data-model 06 9.5, 01 4.5).
// Callers other than events.Unit.Seal are rejected by the lock-order lint (U62).
func NextSyncID(ctx context.Context, tx db.Tx, n int) (last int64, err error) {
	panic("syncid: not implemented (F00-U12, U62)")
}
