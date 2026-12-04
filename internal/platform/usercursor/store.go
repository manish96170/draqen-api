package usercursor

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// The row is keyed by (workspace, user); ws_isolation and user_only (migration 20260101000700) pin both to the transaction's context, so a statement can
// reach no other row. A new row starts at 1 and an update adds exactly 1 whatever is written (trigger user_cursor_must_grow): the value cannot be chosen.
const bumpSQL = `INSERT INTO user_cursors (workspace_id, user_id) VALUES ($1::uuid, $2::uuid)
 ON CONFLICT (workspace_id, user_id) DO UPDATE SET seq = user_cursors.seq + 1 RETURNING seq`

// liveSQL is the liveness probe of the supplied querier (see live in cursor.go).
const liveSQL = `SELECT 1`

const readSQL = `SELECT seq FROM user_cursors WHERE workspace_id = $1::uuid AND user_id = $2::uuid`

// live proves that the supplied handle is an open transaction or savepoint: an ended one refuses the statement (ErrTxMismatch). Any other failure is the caller's.
func live(ctx context.Context, q db.Querier) error {
	b := &pgx.Batch{}
	b.Queue(liveSQL)
	br := q.SendBatch(ctx, b)
	_, err := br.Exec()
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	if errors.Is(err, pgx.ErrTxClosed) {
		return ErrTxMismatch
	}
	return err
}

func bump(ctx context.Context, q db.Querier, ws, user uuid.UUID) (int64, error) {
	return one(ctx, q, bumpSQL, ws, user)
}

func read(ctx context.Context, q db.Querier, ws, user uuid.UUID) (int64, error) {
	n, err := one(ctx, q, readSQL, ws, user)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return n, err
}

// one runs a statement that returns one bigint as a one-statement batch, the sanctioned SQL sink of platform code (rawsqllint).
func one(ctx context.Context, q db.Querier, sql string, args ...any) (n int64, err error) {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	br := q.SendBatch(ctx, b)
	err = br.QueryRow().Scan(&n)
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	if errors.Is(err, pgx.ErrTxClosed) {
		err = ErrTxMismatch
	}
	return n, err
}
