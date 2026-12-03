package visibility

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// stubPgxTx is a transaction handle that must never be queried: the check refuses before any statement.
type stubPgxTx struct {
	pgx.Tx
	conn *pgx.Conn
}

func (s *stubPgxTx) Conn() *pgx.Conn { return s.conn }

// a savepoint handle and a decorator of the same transaction share its connection
type handleOf struct{ *stubPgxTx }

// F00-U66 round 2 (R2-M01): the memo is keyed by the pair of the transaction of the ctx, so a querier of another transaction (or a pool) is refused
// before anything is loaded or cached.
func TestQuerierOfAnotherTransactionIsRefused(t *testing.T) {
	w := newWorld(archetypes())
	c, _ := newTestComposer(t, w, "org")
	a := arche("developer")
	a1, a2 := &stubPgxTx{conn: new(pgx.Conn)}, &stubPgxTx{conn: new(pgx.Conn)}
	ctx := db.WithTxInfo(context.Background(), db.TxInfo{Workspace: wsID, User: usr(a.n), Epochs: epA, Q: db.QuerierOfTx(a1)})
	req := Request{Actor: a.actor(), Atom: "issue.read", Entity: "issue", Alias: "i", Mode: List}
	for name, q := range map[string]db.Querier{"another transaction": a2, "a non-transaction querier": &fakeQ{}} {
		if _, err := c.Compose(ctx, q, req); !errors.Is(err, ErrQuerierMismatch) {
			t.Errorf("%s: got %v, want ErrQuerierMismatch", name, err)
		}
	}
	if loads(c) != 0 {
		t.Fatalf("a refused request loaded %d snapshots", loads(c))
	}
	if !db.SameTx(db.QuerierOfTx(a1), a1) || !db.SameTx(a1, handleOf{a1}) || db.SameTx(a1, a2) || db.SameTx(&fakeQ{}, &fakeQ{}) {
		t.Fatal("SameTx must be true for one transaction only and false for non-transactions")
	}
}
