package slaadapter_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
	"github.com/manish96170/draqen-api/internal/workflow/slaadapter"
)

type call struct {
	ID      uuid.UUID
	Enabled bool
	Source  string
}

type fakePort struct {
	mu      sync.Mutex
	paused  map[uuid.UUID]bool
	calls   []call
	reads   int
	failSet error
	failGet error
}

func (f *fakePort) SetStatusPause(_ context.Context, _ db.Tx, id uuid.UUID, _, _ string, on bool, src string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failSet != nil {
		return 0, f.failSet
	}
	f.calls = append(f.calls, call{id, on, src})
	f.paused[id] = on
	return 1, nil
}

func (f *fakePort) PausedStatuses(_ context.Context, _ db.Querier, _ uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	if f.failGet != nil {
		return nil, f.failGet
	}
	out := map[uuid.UUID]bool{}
	for _, id := range ids {
		if f.paused[id] {
			out[id] = true
		}
	}
	return out, nil
}

type fakeEnts struct {
	entitlements.Service
	err error
}

func (e fakeEnts) Check(context.Context, uuid.UUID, string) error { return e.err }

var errBoom = errors.New("boom")

func ctxWS() (context.Context, uuid.UUID) {
	ws := uuid.New()
	return reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: ws}), ws
}

func chg(id uuid.UUID, on bool) publish.PauseChange {
	return publish.PauseChange{StatusID: id, AppliesTo: publish.AppliesToResolution, ReasonKey: publish.ReasonWaitingOnCust, Enabled: on}
}

func newAdapter(t *testing.T, p *fakePort, e error) *slaadapter.Adapter {
	t.Helper()
	a, err := slaadapter.New(p, fakeEnts{err: e})
	if err != nil {
		t.Fatal(err)
	}
	return a
}
