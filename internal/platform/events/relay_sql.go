package events

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Statements go through a batch, the sanctioned sink of platform code (rawsqllint sql-sink), as the Unit does.
func sqlExec(ctx context.Context, q db.Querier, sql string, args ...any) (int64, error) {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	br := q.SendBatch(ctx, b)
	tag, err := br.Exec()
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	return tag.RowsAffected(), err
}

type batchRow struct{ br pgx.BatchResults }

func (r batchRow) Scan(dest ...any) error {
	err := r.br.QueryRow().Scan(dest...)
	if cerr := r.br.Close(); err == nil {
		err = cerr
	}
	return err
}

func sqlRow(ctx context.Context, q db.Querier, sql string, args ...any) pgx.Row {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	return batchRow{q.SendBatch(ctx, b)}
}

// sqlRows runs one query and calls each for every row; a row, cursor or close error is returned (never an empty result).
func sqlRows(ctx context.Context, q db.Querier, sql string, args []any, each func(pgx.Rows) error) error {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	br := q.SendBatch(ctx, b)
	rows, err := br.Query()
	if err == nil {
		for rows.Next() && err == nil {
			err = each(rows)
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
