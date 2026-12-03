package authzepoch

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// orderSQL reads, from the rows themselves, the highest row this top-level transaction raised and which of the wanted rows it already raised. Rows raised
// inside a savepoint that was rolled back are not there, so nothing stale survives a rollback. The workspace row is the nil subject, the lowest key.
const orderSQL = `SELECT coalesce((SELECT o.subject_id::text FROM authz_epochs o WHERE o.workspace_id = $1::uuid AND o.bumped_txid = pg_current_xact_id()::text::bigint
 ORDER BY o.subject_id DESC LIMIT 1), '00000000-0000-0000-0000-000000000000'),
 coalesce((SELECT array_agg(a.subject_id::text) FROM authz_epochs a WHERE a.workspace_id = $1::uuid AND a.subject_id = ANY($2::uuid[])
 AND a.bumped_txid = pg_current_xact_id()::text::bigint), '{}'::text[])`

// freshRows returns the wanted rows (ascending, the nil subject first when the workspace row is wanted) that this transaction has not raised yet, or
// ErrOutOfOrder when the first of them sorts below a row it already raised: two transactions locking in opposite orders could deadlock.
func freshRows(ctx context.Context, q db.Querier, ws uuid.UUID, want []uuid.UUID) ([]uuid.UUID, error) {
	if len(want) == 0 {
		return nil, nil
	}
	b := &pgx.Batch{}
	b.Queue(orderSQL, ws, want)
	br := q.SendBatch(ctx, b)
	var last string
	var done []string
	err := br.QueryRow().Scan(&last, &done)
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	hi, err := uuid.Parse(last)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(done))
	for _, d := range done {
		seen[d] = true
	}
	fresh := slices.DeleteFunc(slices.Clone(want), func(u uuid.UUID) bool { return seen[u.String()] })
	if len(fresh) > 0 && slices.Compare(fresh[0][:], hi[:]) < 0 {
		return nil, ErrOutOfOrder
	}
	return fresh, nil
}
