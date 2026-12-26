package cycles_test

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// memStore is an in-memory Store with the semantics of PgStore the service relies on: numbering, the overlap rule, optimistic versions, soft delete.
type memStore struct {
	mu        sync.Mutex
	rows      map[uuid.UUID]cycles.Cycle
	issues    map[uuid.UUID]int
	hidden    map[uuid.UUID]bool // teams invisible to every user
	locked    map[uuid.UUID]int  // LockTeam calls per team
	takeOne   bool               // the next InsertNumbered fails once with ErrNumberTaken
	live      int                // LiveCounts calls
	lastFirst int
	getCalls  int
	noKey     bool // List fails like a store without a cursor key
}

func newMem() *memStore {
	return &memStore{rows: map[uuid.UUID]cycles.Cycle{}, issues: map[uuid.UUID]int{}, hidden: map[uuid.UUID]bool{}, locked: map[uuid.UUID]int{}}
}

func (m *memStore) stateOf(ctx context.Context, c cycles.Cycle) cycles.Cycle {
	c.State = cycles.ComputeState(clock.From(ctx).Now(), c)
	return c
}

func (m *memStore) get(ctx context.Context, ws, id uuid.UUID) (cycles.Cycle, error) {
	c, ok := m.rows[id]
	if !ok || c.WorkspaceID != ws || c.DeletedAt != nil {
		return cycles.Cycle{}, cycles.ErrNotFound
	}
	return m.stateOf(ctx, c), nil
}

func (m *memStore) Get(ctx context.Context, _ db.Querier, ws, id uuid.UUID) (cycles.Cycle, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.get(ctx, ws, id)
}

func (m *memStore) Lock(ctx context.Context, q db.Querier, ws, id uuid.UUID) (cycles.Cycle, error) {
	m.getCalls++
	return m.Get(ctx, q, ws, id)
}

func (m *memStore) List(ctx context.Context, _ db.Querier, ws uuid.UUID, in cycles.ListQuery) (cycles.Page[cycles.Cycle], error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.noKey {
		return cycles.Page[cycles.Cycle]{}, cycles.ErrNoCursorKey
	}
	m.lastFirst = in.First
	var p cycles.Page[cycles.Cycle]
	for _, c := range m.rows {
		if c.WorkspaceID == ws && c.TeamID == in.TeamID && (c.DeletedAt == nil || in.IncludeDeleted) {
			p.Nodes = append(p.Nodes, m.stateOf(ctx, c))
		}
	}
	sort.Slice(p.Nodes, func(i, j int) bool { return p.Nodes[i].StartsAt.After(p.Nodes[j].StartsAt) })
	return p, nil
}

func (m *memStore) NextNumber(_ context.Context, _ db.Querier, ws, team uuid.UUID) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, c := range m.rows {
		if c.WorkspaceID == ws && c.TeamID == team && c.Number > n {
			n = c.Number
		}
	}
	return n + 1, nil
}

func (m *memStore) Insert(ctx context.Context, _ db.Querier, in cycles.NewCycle) (cycles.Cycle, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := cycles.Cycle{ID: in.ID, WorkspaceID: in.WorkspaceID, TeamID: in.TeamID, Number: in.Number, Name: in.Name, Description: in.Description,
		StartsAt: in.StartsAt, EndsAt: in.EndsAt, CooldownEndsAt: in.CooldownEndsAt, CapacityUnit: in.CapacityUnit, Version: 1}
	if _, found := m.overlap(c.WorkspaceID, c.TeamID, c.StartsAt, c.CooldownEndsAt, uuid.Nil); found {
		return cycles.Cycle{}, cycles.ErrOverlap
	}
	m.rows[c.ID] = c
	return m.stateOf(ctx, c), nil
}

func (m *memStore) InsertNumbered(ctx context.Context, q db.Querier, in cycles.NewCycle) (cycles.Cycle, error) {
	if m.takeOne {
		m.takeOne = false
		return cycles.Cycle{}, cycles.ErrNumberTaken
	}
	return m.Insert(ctx, q, in)
}

func (m *memStore) overlap(ws, team uuid.UUID, from, to time.Time, except uuid.UUID) (uuid.UUID, bool) {
	for _, c := range m.rows {
		if c.WorkspaceID == ws && c.TeamID == team && c.DeletedAt == nil && c.ID != except && c.StartsAt.Before(to) && from.Before(c.CooldownEndsAt) {
			return c.ID, true
		}
	}
	return uuid.Nil, false
}

func (m *memStore) FindOverlap(_ context.Context, _ db.Querier, ws, team uuid.UUID, from, to time.Time, except uuid.UUID) (uuid.UUID, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.overlap(ws, team, from, to, except)
	return id, ok, nil
}
