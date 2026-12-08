package ratelimit

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type spKind int

const (
	spSave spKind = iota
	spRollback
	spRelease
)

// savepoint isolates the limiter statements: an error inside them is rolled back to here instead of aborting the request transaction.
func savepoint(ctx context.Context, q db.Querier, k spKind) error {
	b := &pgx.Batch{}
	switch k {
	case spSave:
		queue(b, `SAVEPOINT dq_limiter`)
	case spRollback:
		queue(b, `ROLLBACK TO SAVEPOINT dq_limiter`)
	default:
		queue(b, `RELEASE SAVEPOINT dq_limiter`)
	}
	br := q.SendBatch(ctx, b)
	_, err := br.Exec()
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	return err
}
