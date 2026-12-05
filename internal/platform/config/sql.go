package config

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Every statement of this package goes through a one-statement batch, the sink the SQL lint sanctions (as settings, entitlements and events
// do); the statements are constants with the workspace in their arguments.
func batchOf(sql string, args []any) *pgx.Batch {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	return b
}

type batchRow struct {
	pgx.Row
	br pgx.BatchResults
}

func (r batchRow) Scan(dest ...any) error {
	err := r.Row.Scan(dest...)
	if cerr := r.br.Close(); err == nil {
		err = cerr
	}
	return err
}

func queryRow(ctx context.Context, q db.Querier, sql string, args ...any) pgx.Row {
	br := q.SendBatch(ctx, batchOf(sql, args))
	return batchRow{br.QueryRow(), br}
}

func execSQL(ctx context.Context, q db.Querier, sql string, args ...any) (pgconn.CommandTag, error) {
	br := q.SendBatch(ctx, batchOf(sql, args))
	tag, err := br.Exec()
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	return tag, err
}

func queryRows(ctx context.Context, q db.Querier, sql string, args ...any) (pgx.Rows, func(), error) {
	br := q.SendBatch(ctx, batchOf(sql, args))
	rows, err := br.Query()
	if err != nil {
		_ = br.Close()
		return nil, nil, err
	}
	return rows, func() { rows.Close(); _ = br.Close() }, nil
}

// mapWrite turns the two constraint failures a caller can cause into API errors: a second open draft (23505) and a document the CHECK refuses (23514).
func mapWrite(err error) error {
	switch {
	case isUnique(err):
		return conflict(ErrDraftExists, nil)
	case isCheck(err):
		return apperr.Validation(apperr.FieldError{Path: "/document", Message: "the document is above 5000000 bytes", Code: "config.document_invalid"})
	}
	return err
}
