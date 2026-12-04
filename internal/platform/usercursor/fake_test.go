package usercursor

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var (
	ws   = uuid.MustParse("00000000-0000-0000-0000-0000000000a1")
	user = uuid.MustParse("00000000-0000-0000-0000-0000000000c1")
)

type call struct {
	sql  string
	args []any
}

// rec is a pgx.Tx (the embedded nil interface makes it one; only SendBatch is implemented) that records the statements and plays one cursor row.
type rec struct {
	pgx.Tx
	calls  []call
	seq    int64 // 0: no row
	err    error
	conn   *pgx.Conn
	probes int  // liveness probes received
	closed bool // the transaction ended (commit or rollback): every statement fails like pgx.ErrTxClosed
}

// Conn names the transaction: one connection holds one transaction.
func (r *rec) Conn() *pgx.Conn {
	if r.conn == nil {
		r.conn = new(pgx.Conn)
	}
	return r.conn
}

type row struct{ r *rec }

func (x row) Scan(dst ...any) error {
	switch {
	case x.r.err != nil:
		return x.r.err
	case x.r.seq == 0 && len(x.r.calls) > 0 && x.r.calls[len(x.r.calls)-1].sql == readSQL:
		return pgx.ErrNoRows
	}
	*dst[0].(*int64) = x.r.seq
	return nil
}

type results struct {
	pgx.BatchResults
	r *rec
}

func (x results) QueryRow() pgx.Row {
	if x.r.closed {
		return row{&rec{err: pgx.ErrTxClosed}}
	}
	return row{x.r}
}
func (x results) Close() error { return nil }

// Exec is the liveness probe (liveSQL): a closed transaction refuses it like pgx does.
func (x results) Exec() (pgconn.CommandTag, error) {
	if x.r.closed {
		return pgconn.CommandTag{}, pgx.ErrTxClosed
	}
	return pgconn.CommandTag{}, nil
}

func (r *rec) SendBatch(_ context.Context, b *pgx.Batch) pgx.BatchResults {
	for _, q := range b.QueuedQueries {
		if q.SQL == liveSQL {
			r.probes++
			continue
		}
		r.calls = append(r.calls, call{q.SQL, q.Arguments})
		if q.SQL == bumpSQL {
			r.seq++
		}
	}
	return results{r: r}
}

func inTx(q *rec) context.Context {
	return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws, User: user, Q: db.QuerierOfTx(q)})
}
