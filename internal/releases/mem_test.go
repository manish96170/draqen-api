package releases_test

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/releases"
)

// memStore is an in-memory Store with the semantics of PgStore that the service relies on: unique names per scope, optimistic versions,
// published-release blocking, scope checks against a table of issue scopes, and a team-privacy rule.
type memStore struct {
	mu        sync.Mutex
	rows      map[uuid.UUID]releases.Version
	issues    map[uuid.UUID]issueScope
	published map[uuid.UUID]bool
	private   map[uuid.UUID]bool // teams hidden from everyone
	links     map[uuid.UUID]int  // issue_versions rows per version
	seq       int
	lastFirst int // the first of the last list call
}

type issueScope struct {
	team uuid.UUID
	proj *uuid.UUID
}

func newMem() *memStore {
	return &memStore{rows: map[uuid.UUID]releases.Version{}, issues: map[uuid.UUID]issueScope{}, published: map[uuid.UUID]bool{},
		private: map[uuid.UUID]bool{}, links: map[uuid.UUID]int{}}
}

func scopeKey(v releases.Version) string {
	id := uuid.Nil
	if v.TeamID != nil {
		id = *v.TeamID
	} else if v.ProjectID != nil {
		id = *v.ProjectID
	}
	return string(v.ScopeType) + "/" + id.String()
}

func (m *memStore) get(ws, id uuid.UUID) (releases.Version, error) {
	v, ok := m.rows[id]
	if !ok || v.WorkspaceID != ws || v.DeletedAt != nil {
		return releases.Version{}, releases.ErrNotFound
	}
	return v, nil
}

func (m *memStore) Get(_ context.Context, _ db.Querier, ws, id uuid.UUID) (releases.Version, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.get(ws, id)
}

func (m *memStore) Lock(ctx context.Context, q db.Querier, ws, id uuid.UUID) (releases.Version, error) {
	return m.Get(ctx, q, ws, id)
}

func (m *memStore) Insert(_ context.Context, _ db.Querier, in releases.NewVersion) (releases.Version, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := releases.Version{ID: in.ID, WorkspaceID: in.WorkspaceID, ScopeType: in.ScopeType, TeamID: in.TeamID, ProjectID: in.ProjectID, Name: in.Name,
		Description: in.Description, State: releases.StatePlanned, StartDate: in.StartDate, ReleaseDate: in.ReleaseDate, SortKey: in.SortKey, Origin: "native", Version: 1}
	for _, o := range m.rows {
		if o.DeletedAt == nil && scopeKey(o) == scopeKey(v) && strings.EqualFold(o.Name, v.Name) {
			return releases.Version{}, releases.ErrNameTaken
		}
	}
	m.rows[v.ID] = v
	return v, nil
}

func (m *memStore) Update(_ context.Context, _ db.Querier, ws, id uuid.UUID, expected int, c releases.Change) (releases.Version, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, err := m.get(ws, id)
	if err != nil {
		return v, err
	}
	if v.Version != expected {
		return v, releases.ErrVersionConflict
	}
	if c.Name != nil {
		for _, o := range m.rows {
			if o.ID != id && o.DeletedAt == nil && scopeKey(o) == scopeKey(v) && strings.EqualFold(o.Name, *c.Name) {
				return v, releases.ErrNameTaken
			}
		}
		v.Name = *c.Name
	}
	if c.State != nil {
		v.State = *c.State
	}
	if c.SortKey != nil {
		v.SortKey = *c.SortKey
	}
	if c.ReleasedAt.Set {
		v.ReleasedAt = c.ReleasedAt.Val
	}
	if c.ArchivedAt.Set {
		v.ArchivedAt = c.ArchivedAt.Val
	}
	if c.Description.Set {
		v.Description = c.Description.Val
	}
	if c.StartDate.Set {
		v.StartDate = c.StartDate.Val
	}
	if c.ReleaseDate.Set {
		v.ReleaseDate = c.ReleaseDate.Val
	}
	v.Version++
	m.rows[id] = v
	return v, nil
}

func (m *memStore) SoftDelete(_ context.Context, _ db.Querier, ws, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, err := m.get(ws, id)
	if err != nil {
		return err
	}
	if m.published[id] {
		return releases.ErrReleasePublished
	}
	now := t0
	v.DeletedAt = &now
	m.rows[id], m.links[id] = v, 0
	return nil
}

func (m *memStore) SortKeyBefore(_ context.Context, _ db.Querier, _ uuid.UUID, _ *uuid.UUID) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	return fmt.Sprintf("k%04d", m.seq), nil
}
