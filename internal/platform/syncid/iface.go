package syncid

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Allocate calls next_sync_id(ws, n) and returns the LAST id of the range; n=1 returns the sync_id; one call per bulk chunk.
func Allocate(ctx context.Context, tx db.Tx, ws uuid.UUID, n int) (last int64, err error) {
	panic("syncid: not implemented (F00-U12, U62)")
}
