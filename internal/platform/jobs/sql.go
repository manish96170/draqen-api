package jobs

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Statements go through a one-statement batch, the sanctioned sink of platform code (rawsqllint sql-sink), as events and idempotency do.
type batchRow struct{ br pgx.BatchResults }

func (r batchRow) Scan(dest ...any) error {
	defer func() { _ = r.br.Close() }()
	return r.br.QueryRow().Scan(dest...)
}

func rowSQL(ctx context.Context, q db.Querier, sql string, args ...any) pgx.Row {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	return batchRow{q.SendBatch(ctx, b)}
}
