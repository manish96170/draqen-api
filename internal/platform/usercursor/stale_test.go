package usercursor

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// U65-1: a transaction context whose transaction ended is stale even when a new transaction runs on the same connection. The connection alone does not
// identify a transaction, so a call whose context transaction is closed is refused and reaches no statement of the new transaction.
func TestStaleTransactionContextOnAReusedConnection(t *testing.T) {
	old := &rec{}
	ctx := inTx(old)
	old.closed = true
	fresh := &rec{conn: old.Conn()}
	if n, err := Bump(ctx, fresh, ws, user); !errors.Is(err, ErrTxMismatch) || n != 0 {
		t.Fatalf("Bump: %d, %v, want ErrTxMismatch", n, err)
	}
	if _, err := Read(ctx, fresh, ws, user); !errors.Is(err, ErrTxMismatch) {
		t.Fatalf("Read: %v, want ErrTxMismatch", err)
	}
	if _, _, err := Since(ctx, fresh, ws, user, 0); !errors.Is(err, ErrTxMismatch) {
		t.Fatalf("Since: %v, want ErrTxMismatch", err)
	}
	if len(fresh.calls) != 0 {
		t.Fatalf("a stale context reached the new transaction: %d statements", len(fresh.calls))
	}
}

// U65-R2-1: the reverse direction. The supplied querier is an ended transaction (or an ended savepoint) of this connection while the context's
// transaction is live: the call is refused and nothing is written by the live transaction.
func TestClosedSuppliedQuerierIsRefused(t *testing.T) {
	live := &rec{}
	ctx := inTx(live)
	for name, closed := range map[string]db.Querier{
		"an ended transaction":    &rec{conn: live.Conn(), closed: true},
		"an ended savepoint":      savepoint{&rec{conn: live.Conn(), closed: true}},
		"a decorator of an ended": struct{ db.Querier }{&rec{conn: live.Conn(), closed: true}},
	} {
		if n, err := Bump(ctx, closed, ws, user); !errors.Is(err, ErrTxMismatch) && !errors.Is(err, ErrNoTxContext) || n != 0 {
			t.Errorf("Bump with %s: %d, %v", name, n, err)
		}
		if _, err := Read(ctx, closed, ws, user); !errors.Is(err, ErrTxMismatch) && !errors.Is(err, ErrNoTxContext) {
			t.Errorf("Read with %s: %v", name, err)
		}
		if _, _, err := Since(ctx, closed, ws, user, 0); !errors.Is(err, ErrTxMismatch) && !errors.Is(err, ErrNoTxContext) {
			t.Errorf("Since with %s: %v", name, err)
		}
	}
	if len(live.calls) != 0 {
		t.Fatalf("a closed supplied querier let the live transaction write: %d statements", len(live.calls))
	}
}
