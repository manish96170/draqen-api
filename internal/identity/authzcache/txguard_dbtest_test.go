//go:build dbtest

package authzcache_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/identity/authzcache"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// F02-03 follow-up: the querier of a writing transaction of the same workspace is refused for the context of a read-only one, so uncommitted state
// cannot reach the shared cache; the querier of the context itself is still served.
func TestQuerierOfAWritingTransactionIsRefused(t *testing.T) {
	r := newRig(t, nil)
	user := idOf(wsA, "own")
	r.read(t, wsA, user, func(ro context.Context, q db.Querier) {
		err := r.dbh.WithTx(actorCtx(wsA, user, "internal"), db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
			if _, err := r.l.Actor(ro, tx, wsA, user); !errors.Is(err, authzcache.ErrQuerierMismatch) {
				t.Errorf("actor: %v", err)
			}
			if _, err := r.l.Workspace(ro, tx, wsA); !errors.Is(err, authzcache.ErrQuerierMismatch) {
				t.Errorf("workspace: %v", err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.l.Actor(ro, q, wsA, user); err != nil {
			t.Errorf("own querier: %v", err)
		}
	})
}
