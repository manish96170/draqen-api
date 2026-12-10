package authzcache

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// stubPgxTx names a transaction by its connection only: it is never queried.
type stubPgxTx struct {
	pgx.Tx
	conn *pgx.Conn
}

func (s *stubPgxTx) Conn() *pgx.Conn { return s.conn }

// inTx is the fake querier as a statement handle of a (stub) transaction.
type inTx struct {
	*fakeQ
	tx *stubPgxTx
}

func (h inTx) Raw() pgx.Tx { return h.tx }

func txCtx(q db.Querier, writes bool) context.Context {
	return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: wsA, User: u1, Q: q, Writes: writes})
}

func TestQuerierOfAnotherTransactionIsRefused(t *testing.T) {
	r := newRig(t, nil)
	ro := inTx{r.q, &stubPgxTx{conn: new(pgx.Conn)}}
	rw := inTx{r.q, &stubPgxTx{conn: new(pgx.Conn)}}
	ctx := txCtx(ro, false)
	for name, q := range map[string]db.Querier{"writing transaction": rw, "non-transaction": r.q} {
		if _, err := r.l.Workspace(ctx, q, wsA); !errors.Is(err, ErrQuerierMismatch) {
			t.Errorf("%s workspace: %v", name, err)
		}
		if _, err := r.l.Actor(ctx, q, wsA, u2); !errors.Is(err, ErrQuerierMismatch) {
			t.Errorf("%s actor: %v", name, err)
		}
		if _, err := r.l.Epochs(ctx, q, wsA, u2); !errors.Is(err, ErrQuerierMismatch) {
			t.Errorf("%s epochs: %v", name, err)
		}
	}
	if r.l.wsC.size() != 0 || r.l.acC.size() != 0 || len(r.q.calls) != 0 {
		t.Fatalf("a refused call cached or queried: ws=%d actor=%d calls=%v", r.l.wsC.size(), r.l.acC.size(), r.q.calls)
	}
}

func TestQuerierOfTheSameTransactionIsAccepted(t *testing.T) {
	r := newRig(t, nil)
	tx := &stubPgxTx{conn: new(pgx.Conn)}
	ctx := txCtx(inTx{r.q, tx}, false)
	if _, err := r.l.Actor(ctx, inTx{r.q, tx}, wsA, u2); err != nil {
		t.Fatalf("same transaction: %v", err)
	}
	if r.l.acC.size() != 1 {
		t.Errorf("the read-only transaction did not fill the cache: %d", r.l.acC.size())
	}
}
