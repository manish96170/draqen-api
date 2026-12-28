package authzinv

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authzepoch"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func id(n byte) uuid.UUID { return uuid.UUID{15: n} }

var (
	wsA, wsB = id(1), id(2)
	u1, u2   = id(11), id(12)
)

type spy struct {
	mu      sync.Mutex
	bumps   []authzepoch.Change
	evs     []events.Event
	bumpErr error
	seal    bool
}

func install(t *testing.T) *spy {
	t.Helper()
	s := &spy{}
	ob, oe, os := bumpFn, emitFn, sealed
	bumpFn = func(_ context.Context, _ db.Querier, _ uuid.UUID, c authzepoch.Change) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.bumps = append(s.bumps, c)
		return s.bumpErr
	}
	emitFn = func(_ context.Context, _ db.Tx, ev events.Event) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.evs = append(s.evs, ev)
		return nil
	}
	sealed = func(db.Tx) bool { return s.seal }
	t.Cleanup(func() { bumpFn, emitFn, sealed = ob, oe, os })
	return s
}

func run(ws uuid.UUID, fn func(ctx context.Context, tx db.Tx) error) error {
	d := &testkit.DB{As: reqctx.Actor{WorkspaceID: ws, UserID: u1}}
	return d.WithTx(context.Background(), db.TxOptions{}, fn)
}
