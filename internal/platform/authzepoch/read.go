package authzepoch

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const readSQL = `SELECT coalesce((SELECT r.authz_epoch FROM authz_epochs r WHERE r.workspace_id = $1::uuid AND r.subject_id = '00000000-0000-0000-0000-000000000000'::uuid), 0),
 coalesce((SELECT s.authz_epoch FROM authz_epochs s WHERE s.workspace_id = $1::uuid AND s.subject_id = $2::uuid), 0)`

// Read returns the epoch pair of one member as the transaction q sees it right now, in one statement (one snapshot). It is the implementation of
// authz.SnapshotLoader.Epochs for a member other than the one app.set_context ran for (an Explain target, on_behalf_of): same transaction, same
// source as the pair in db.TxInfo. After a Bump in the same transaction it returns the bumped values, which differ from TxInfo.Epochs, so a
// snapshot loaded after the bump never matches the key the transaction started with and is not cached under it. Zero means "not loaded".
func Read(ctx context.Context, q db.Querier, ws, user uuid.UUID) (reqctx.Epochs, error) {
	if err := check(ctx, ws); err != nil {
		return reqctx.Epochs{}, err
	}
	b := &pgx.Batch{}
	b.Queue(readSQL, ws, user)
	br := q.SendBatch(ctx, b)
	var e reqctx.Epochs
	err := br.QueryRow().Scan(&e.Roles, &e.Subject)
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	return e, err
}
