package gate

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// sender is the part of db.Querier and pgx.Tx the gate uses: every statement is a one-statement batch, the sanctioned SQL sink (rawsqllint).
type sender interface {
	SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults
}

// eachRow runs a statement and calls fn for every row; the results are closed before it returns.
func eachRow(ctx context.Context, q sender, sql string, args []any, fn func(pgx.Rows) error) error {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	br := q.SendBatch(ctx, b)
	rows, err := br.Query()
	if err == nil {
		for rows.Next() && err == nil {
			err = fn(rows)
		}
		rows.Close()
		if err == nil {
			err = rows.Err()
		}
	}
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	return err
}
