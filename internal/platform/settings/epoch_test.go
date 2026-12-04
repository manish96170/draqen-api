package settings

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// The local epoch moves only when the transaction commits: a rollback (or a retry) leaves no mark.
type hookTx struct {
	db.Tx
	hooks []func(context.Context)
}

func (h *hookTx) OnCommit(f func(context.Context)) { h.hooks = append(h.hooks, f) }

func TestLocalEpochBumpIsUndoneByRollback(t *testing.T) {
	l := NewLocalEpochs()
	tx := &hookTx{}
	must(t, l.Bump(context.Background(), tx, wsA))
	if n, _ := l.Epoch(context.Background(), wsA); n != 0 {
		t.Fatal("no bump before commit")
	}
	for _, h := range tx.hooks { // commit
		h(context.Background())
	}
	if n, _ := l.Epoch(context.Background(), wsA); n != 1 {
		t.Fatalf("committed bump = %d", n)
	}
	rolled := &hookTx{}
	must(t, l.Bump(context.Background(), rolled, wsA)) // never committed: its hooks never run
	if n, _ := l.Epoch(context.Background(), wsA); n != 1 {
		t.Fatalf("a rolled back bump left a mark: %d", n)
	}
	if n, _ := l.Epoch(context.Background(), wsB); n != 0 {
		t.Fatal("another workspace is untouched")
	}
}

func TestResolveFailsClosedOutsideTheTransaction(t *testing.T) {
	e, q, ctx, _ := cacheRig(t, nil)
	if _, err := e.Resolve(context.Background(), q, wsA, "comments.allow_threads", Context{}); !errors.Is(err, ErrNoTxContext) {
		t.Fatalf("bare context: %v", err)
	}
	if _, err := e.Resolve(ctx, q, wsB, "comments.allow_threads", Context{}); !errors.Is(err, ErrForeignWorkspace) {
		t.Fatalf("another workspace: %v", err)
	}
	if _, err := e.Resolve(ctx, q, uuid.Nil, "comments.allow_threads", Context{}); !errors.Is(err, ErrForeignWorkspace) {
		t.Fatalf("nil workspace: %v", err)
	}
	if _, err := e.Resolve(ctx, q, wsA, "no.such_key", Context{}); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("unknown key: %v", err)
	}
	if q.count() != 0 {
		t.Fatal("a refused call must not query")
	}
}

func failEpoch(context.Context, uuid.UUID) (int64, error) { return 0, errors.New("down") }

func TestEpochErrorDeniesTheRead(t *testing.T) {
	e, q, ctx, _ := cacheRig(t, func(d *Deps) { d.Epoch, d.Bump = failEpoch, NewLocalEpochs().Bump })
	if _, err := e.Resolve(ctx, q, wsA, "comments.allow_threads", Context{}); err == nil {
		t.Fatal("an unreadable epoch must deny, not serve defaults")
	}
}

func TestEpochAndBumpComeAsAPair(t *testing.T) {
	l := NewLocalEpochs()
	if _, err := New(Deps{Registry: mustReg(t, ex), Clock: newClock(), Epoch: l.Epoch}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("Epoch without Bump must be refused: %v", err)
	}
	if _, err := New(Deps{Registry: mustReg(t, ex), Clock: newClock(), Bump: l.Bump}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("Bump without Epoch must be refused: %v", err)
	}
}
