package tenancy

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

var errDown = errors.New("control plane down")

// memStore is a ControlStore with call counters, an outage switch and an optional gate that holds ByID/BySlug until released.
type memStore struct {
	mu                       sync.Mutex
	rows                     map[uuid.UUID]Placement
	down                     bool
	byID, bySlug, limitCalls atomic.Int32
	gate                     chan struct{}
}

func (m *memStore) put(p Placement) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rows == nil {
		m.rows = map[uuid.UUID]Placement{}
	}
	m.rows[p.WorkspaceID] = clonePlacement(p)
}

func (m *memStore) setDown(v bool) {
	m.mu.Lock()
	m.down = v
	m.mu.Unlock()
}

// get snapshots the row first and only then waits for the gate, like a read that started before a later write.
func (m *memStore) get(ws uuid.UUID, slug string) (Placement, error) {
	m.mu.Lock()
	var out Placement
	err := ErrUnknownTenant
	switch {
	case m.down:
		err = errDown
	default:
		for _, p := range m.rows {
			if p.WorkspaceID == ws || (slug != "" && p.Slug == slug) {
				out, err = clonePlacement(p), nil
			}
		}
	}
	gate := m.gate
	m.mu.Unlock()
	if gate != nil {
		<-gate
	}
	return out, err
}

func (m *memStore) ByID(_ context.Context, ws uuid.UUID) (Placement, error) {
	m.byID.Add(1)
	return m.get(ws, "")
}

func (m *memStore) BySlug(_ context.Context, slug string) (Placement, error) {
	m.bySlug.Add(1)
	return m.get(uuid.Nil, slug)
}

func (m *memStore) Limits(_ context.Context, ws uuid.UUID) (Limits, error) {
	m.limitCalls.Add(1)
	p, err := m.get(ws, "")
	return p.Limits, err
}

func (m *memStore) List(context.Context, ListFilter) ([]Placement, error) { return nil, nil }

var t0 = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func newRig(t *testing.T) (*PlacementResolver, *memStore, *clock.FakeClock) {
	t.Helper()
	st, clk := &memStore{}, clock.Fake(t0)
	r, err := NewPlacementResolver(st, Options{Clock: clk, Jitter: func() float64 { return 0.5 }})
	if err != nil {
		t.Fatal(err)
	}
	return r, st, clk
}

func placement(slug string, s Status, epoch int64) Placement {
	return Placement{WorkspaceID: uuid.New(), Slug: slug, DatabaseRef: "primary", Tier: TierPooled, Epoch: epoch, Status: s,
		Limits: Limits{RPS: 50, KillSwitches: map[string]bool{"ai": true}}}
}
