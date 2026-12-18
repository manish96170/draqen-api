package cycles_test

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

func (m *memStore) Update(ctx context.Context, _ db.Querier, ws, id uuid.UUID, expected int, p cycles.Patch) (cycles.Cycle, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, err := m.get(ctx, ws, id)
	if err != nil {
		return c, err
	}
	if c.Version != expected {
		return c, cycles.ErrVersionConflict
	}
	c = applyPatch(c, p)
	c.Version++
	m.rows[id] = c
	return m.stateOf(ctx, c), nil
}

func applyPatch(c cycles.Cycle, p cycles.Patch) cycles.Cycle {
	if p.Name != nil || p.ClearName {
		c.Name = p.Name
	}
	if p.Description != nil || p.ClearDescription {
		c.Description = p.Description
	}
	if p.StartsAt != nil {
		c.StartsAt = *p.StartsAt
	}
	if p.EndsAt != nil {
		c.EndsAt = *p.EndsAt
	}
	if p.CooldownEndsAt != nil {
		c.CooldownEndsAt = *p.CooldownEndsAt
	}
	if p.CapacityUnit != nil {
		c.CapacityUnit = *p.CapacityUnit
	}
	return c
}

func (m *memStore) LockTeam(_ context.Context, _ db.Querier, team uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.locked[team]++
	return nil
}

func (m *memStore) IssueCount(_ context.Context, _ db.Querier, _, id uuid.UUID) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.issues[id], nil
}

func (m *memStore) SoftDelete(_ context.Context, _ db.Querier, ws, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.rows[id]
	if !ok || c.WorkspaceID != ws || c.DeletedAt != nil {
		return cycles.ErrNotFound
	}
	now := time.Unix(1, 0)
	c.DeletedAt, c.Version = &now, c.Version+1
	m.rows[id] = c
	return nil
}

func (m *memStore) LiveCounts(_ context.Context, _ db.Querier, _ visibility.Composer, _ reqctx.Actor, c cycles.Cycle) (cycles.Counters, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.live++
	return cycles.Counters{Scope: 7}, nil
}

func (m *memStore) TeamVisible(_ context.Context, _ db.Querier, _, _, team uuid.UUID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.hidden[team], nil
}
