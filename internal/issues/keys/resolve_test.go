package keys

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

type probeVisibility struct {
	calls int
	err   error
}

func (p *probeVisibility) Compose(context.Context, db.Querier, visibility.Request) (visibility.Composed, error) {
	p.calls++
	return visibility.Composed{}, p.err
}

func TestResolveAlwaysUnavailableWithoutConsultingProviders(t *testing.T) {
	ws, user := uuid.New(), uuid.New()
	tx := newFakeTx()
	failed := &probeVisibility{err: errors.New("provider failure")}
	allowed := &probeVisibility{}
	for _, tc := range []struct {
		actor reqctx.Actor
		ref   string
		vis   visibility.Composer
	}{
		{reqctx.Actor{WorkspaceID: ws, UserID: user}, "ABC-2", nil},
		{reqctx.Actor{WorkspaceID: ws, UserID: user}, "ABC-2", failed},
		// The same answer holds for a possible current/old-key collision.
		{reqctx.Actor{WorkspaceID: ws, UserID: user}, "ABC-2", allowed},
		{reqctx.Actor{WorkspaceID: ws, UserID: user}, "absent", allowed},
		{reqctx.Actor{WorkspaceID: uuid.New(), UserID: user}, uuid.NewString(), allowed},
	} {
		got, err := Resolve(txContext(tx, ws), tx, tc.actor, tc.ref, tc.vis)
		if !errors.Is(err, ErrResolverUnavailable) || got.ID != uuid.Nil || got.CanonicalIdentifier != "" || got.MovedTo != nil {
			t.Fatalf("result=%+v err=%v", got, err)
		}
	}
	if failed.calls != 0 || allowed.calls != 0 || len(tx.statements) != 0 {
		t.Fatal("unavailable resolver must not inspect rows or consult providers")
	}
}
