package syncid

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func NextSyncID(ctx context.Context, tx db.Tx, n int) (int64, error) { return 0, nil }
