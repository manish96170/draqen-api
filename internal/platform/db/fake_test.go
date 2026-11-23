package db

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func pgErr(code string) error { return &pgconn.PgError{Code: code, Message: "injected"} }

type stmt struct {
	sql  string
	args []any
}

// fakeTx records statements; unimplemented pgx.Tx methods panic on the nil embedded interface.
type fakeTx struct {
	pgx.Tx
	f      *fakePool
	n      int // attempt index
	stmts  []stmt
	closed bool
}

func (t *fakeTx) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	t.f.mu.Lock()
	t.stmts = append(t.stmts, stmt{sql, args})
	t.f.log = append(t.f.log, "q:"+firstWord(sql))
	t.f.mu.Unlock()
	if sql == setContextSQL || sql == timeoutsSQL {
		if t.f.ctxErr != nil {
			if err := t.f.ctxErr(t.n); err != nil {
				return row{err: err}
			}
		}
		if sql == timeoutsSQL {
			return row{vals: []any{"", "", ""}}
		}
		return row{vals: []any{t.f.roles, t.f.subject, "", "", ""}}
	}
	return row{vals: []any{int64(1)}}
}

func (t *fakeTx) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	t.f.mu.Lock()
	t.f.log = append(t.f.log, "x:"+firstWord(sql))
	t.f.mu.Unlock()
	return pgconn.CommandTag{}, nil
}

func (t *fakeTx) Commit(context.Context) error {
	t.f.mu.Lock()
	defer t.f.mu.Unlock()
	t.f.log = append(t.f.log, "commit")
	if t.f.commitErr != nil {
		if err := t.f.commitErr(t.n); err != nil {
			return err
		}
	}
	t.closed = true
	t.f.committed++
	return nil
}

func (t *fakeTx) Rollback(context.Context) error {
	t.f.mu.Lock()
	defer t.f.mu.Unlock()
	if t.closed {
		return pgx.ErrTxClosed
	}
	t.closed = true
	t.f.log = append(t.f.log, "rollback")
	t.f.rollbacks++
	return nil
}

func firstWord(s string) string { return strings.Fields(s + " ")[0] }

type row struct {
	vals []any
	err  error
}

func (r row) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	for i, d := range dest {
		switch p := d.(type) {
		case *pgtype.Int8:
			v, _ := r.vals[i].(int64)
			*p = pgtype.Int8{Int64: v, Valid: r.vals[i] != nil}
		case *string:
			*p, _ = r.vals[i].(string)
		case *bool:
			*p, _ = r.vals[i].(bool)
		}
	}
	return nil
}
