package authzepoch

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type savepoint struct{ *rec }

type opaque struct{ db.Querier }

// R3-M03 and R3-N01: q must be the transaction of the ctx. Another transaction, or a handle that hides it, is refused before any statement; a savepoint
// handle or a decorator of the same transaction (same connection) is accepted.
func TestQuerierMustBeTheTransactionOfTheContext(t *testing.T) {
	q, other := &rec{}, &rec{}
	ctx := inTx(q)
	for name, bad := range map[string]db.Querier{"another transaction": other, "a handle that hides the transaction": opaque{q}} {
		if err := BumpRoles(ctx, bad, ws); !errors.Is(err, ErrTxMismatch) && !errors.Is(err, ErrNoTxContext) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := Read(ctx, bad, ws, uuid.New()); err == nil {
			t.Errorf("%s: read accepted", name)
		}
	}
	if err := BumpRoles(ctx, other, ws); !errors.Is(err, ErrTxMismatch) {
		t.Errorf("another real transaction: %v", err)
	}
	if len(q.calls)+len(other.calls) != 0 {
		t.Fatalf("a refused call reached a database: %d", len(q.calls)+len(other.calls))
	}
	if err := BumpRoles(ctx, savepoint{q}, ws); err != nil {
		t.Fatalf("a savepoint handle of the transaction: %v", err)
	}
}
