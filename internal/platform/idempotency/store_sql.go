package idempotency

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Statements go through a one-statement batch, the sanctioned sink of platform code (rawsqllint sql-sink), as events does.
func execSQL(ctx context.Context, tx db.Tx, sql string, args ...any) (pgconn.CommandTag, error) {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	br := tx.SendBatch(ctx, b)
	defer func() { _ = br.Close() }()
	return br.Exec()
}

type batchRow struct{ br pgx.BatchResults }

func (r batchRow) Scan(dest ...any) error {
	defer func() { _ = r.br.Close() }()
	return r.br.QueryRow().Scan(dest...)
}

func rowSQL(ctx context.Context, tx db.Tx, sql string, args ...any) pgx.Row {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	return batchRow{tx.SendBatch(ctx, b)}
}
