package syncid

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// MaxRange bounds n and equals the limit inside ops.next_sync_id (n between 1 and 100000, U80 M02): a chunk reserves one id for its whole transaction.
const MaxRange = 100000

var (
	ErrBadCount = errors.New("syncid: n must be between 1 and MaxRange")
	ErrNoTx     = errors.New("syncid: nil transaction")
)

// allocSQL calls the SECURITY DEFINER function of data-model 06 9.5; the workspace comes from the transaction GUC, never from an argument.
const allocSQL = "SELECT ops.next_sync_id($1::int)"

// NextSyncID calls ops.next_sync_id(n) and returns the LAST id of the range; n=1 returns the sync_id; one call per bulk chunk.
// The workspace is read from the GUC app.workspace_id set by app.set_context and is never passed (data-model 06 9.5, 01 4.5).
// Callers other than events.Unit.Seal are rejected by the lock-order lint (tools/lint/lockorderlint, U62).
func NextSyncID(ctx context.Context, tx db.Tx, n int) (last int64, err error) {
	if tx == nil {
		return 0, ErrNoTx
	}
	if n < 1 || n > MaxRange {
		return 0, ErrBadCount
	}
	b := &pgx.Batch{}
	b.Queue(allocSQL, n)
	br := tx.SendBatch(ctx, b)
	scanErr := br.QueryRow().Scan(&last)
	if closeErr := br.Close(); scanErr == nil {
		scanErr = closeErr
	}
	if scanErr != nil {
		return 0, &allocError{scanErr}
	}
	if last < int64(n) {
		return 0, fmt.Errorf("syncid: allocate: counter returned %d for a range of %d", last, n)
	}
	return last, nil
}

// allocError hides the text of the database error (it can carry values) and keeps the cause for errors.Is and As.
type allocError struct{ cause error }

func (e *allocError) Error() string { return "syncid: allocation failed" }
func (e *allocError) Unwrap() error { return e.cause }
