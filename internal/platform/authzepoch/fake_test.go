package authzepoch

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type call struct {
	sql  string
	args []any
}

// rec is a pgx.Tx (the embedded nil interface makes it one; only SendBatch is implemented) that records the statements and plays the part of the rows
// bumped_mark marks: the rows this transaction raised. savepointRollback forgets them like a rollback to a savepoint does.
type rec struct {
	pgx.Tx
	calls  []call
	err    error
	row    [2]int64
	raised []uuid.UUID
	scan   func(dst ...any) error
	conn   *pgx.Conn
}

// Conn names the transaction: one connection holds one transaction.
func (r *rec) Conn() *pgx.Conn {
	if r.conn == nil {
		r.conn = new(pgx.Conn)
	}
	return r.conn
}

var ws = uuid.MustParse("00000000-0000-0000-0000-0000000000a1")

func inTx(q *rec) context.Context {
	return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws, Q: db.QuerierOfTx(q)})
}

func ids(n ...byte) []uuid.UUID {
	out := make([]uuid.UUID, len(n))
	for i, b := range n {
		out[i][15] = b
	}
	return out
}

func (r *rec) savepointRollback() { r.raised = nil }

// writes are the statements that changed rows, without the read of the order check.
func (r *rec) writes() (out []call) {
	for _, c := range r.calls {
		if c.sql != orderSQL {
			out = append(out, c)
		}
	}
	return out
}

func (r *rec) raise(u uuid.UUID) {
	if !slices.Contains(r.raised, u) {
		r.raised = append(r.raised, u)
	}
}

type results struct {
	pgx.BatchResults
	r *rec
}

func (x results) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, x.r.err }
func (x results) Close() error                     { return nil }
func (x results) QueryRow() pgx.Row                { return fakeRow{x.r} }

type fakeRow struct{ r *rec }

func (f fakeRow) Scan(dst ...any) error {
	if f.r.scan != nil {
		return f.r.scan(dst...)
	}
	*dst[0].(*int64), *dst[1].(*int64) = f.r.row[0], f.r.row[1]
	return nil
}

func (r *rec) SendBatch(_ context.Context, b *pgx.Batch) pgx.BatchResults {
	for _, q := range b.QueuedQueries {
		r.calls = append(r.calls, call{q.SQL, q.Arguments})
		switch q.SQL {
		case orderSQL:
			want := q.Arguments[1].([]uuid.UUID)
			var hi uuid.UUID
			var done []string
			for _, u := range r.raised {
				if slices.Compare(u[:], hi[:]) > 0 {
					hi = u
				}
				if slices.Contains(want, u) {
					done = append(done, u.String())
				}
			}
			r.scan = func(dst ...any) error { *dst[0].(*string), *dst[1].(*[]string) = hi.String(), done; return nil }
		case rolesSQL:
			r.raise(uuid.Nil)
			r.scan = nil
		case subjectsSQL:
			for _, u := range q.Arguments[1].([]uuid.UUID) {
				r.raise(u)
			}
			r.scan = nil
		}
	}
	return results{r: r}
}
