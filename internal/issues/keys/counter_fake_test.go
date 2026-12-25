package keys

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type fakePG struct {
	pgx.Tx
	conn *pgx.Conn
}

func (p *fakePG) Conn() *pgx.Conn { return p.conn }

type fakeTx struct {
	db.Tx
	db.Parts
	pg          *fakePG
	statements  []string
	args        [][]any
	first       int64
	execErr     error
	scanErr     error
	stagedLock  bool
	stagedCount bool
	persisted   bool
}

func newFakeTx() *fakeTx      { return &fakeTx{pg: &fakePG{conn: &pgx.Conn{}}, first: 1} }
func (f *fakeTx) Raw() pgx.Tx { return f.pg }
func (f *fakeTx) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	f.statements = append(f.statements, sql)
	f.args = append(f.args, args)
	return pgconn.CommandTag{}, f.execErr
}
func (f *fakeTx) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	f.statements = append(f.statements, sql)
	f.args = append(f.args, args)
	return fakeRow{f}
}
func (f *fakeTx) commit(ctx context.Context) error {
	if err := f.RunBeforeCommit(ctx); err != nil {
		return err
	}
	f.persisted = f.stagedLock || f.stagedCount
	return nil
}

type fakeRow struct{ tx *fakeTx }

func (r fakeRow) Scan(d ...any) error {
	if r.tx.scanErr != nil {
		return r.tx.scanErr
	}
	r.tx.stagedCount = true
	*d[0].(*int64) = r.tx.first
	return nil
}

func txContext(tx *fakeTx, ws uuid.UUID) context.Context {
	return db.WithTxInfo(context.Background(), db.TxInfo{Q: tx, Workspace: ws, Writes: true})
}
