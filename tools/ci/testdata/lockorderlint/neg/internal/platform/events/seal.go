package events

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/syncid"
)

type Unit struct{ tx db.Tx }

func (u *Unit) Seal(ctx context.Context) (int64, error) {
	id, err := syncid.NextSyncID(ctx, u.tx, 1)
	if err != nil {
		return 0, err
	}
	_, err = u.tx.Exec(ctx, "INSERT INTO change_log (sync_id) VALUES ($1)", id)
	return id, err
}
