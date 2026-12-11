package issueviews_test

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/issueviews"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// memStore is an in-memory DisplayStore with the semantics of PgDisplayStore (rows keyed by workspace, view and user). Without views
// every view exists.
type memStore struct {
	mu    sync.Mutex
	views map[uuid.UUID]bool
	// vanishAfterCheck makes the view invisible right after ViewTeam answered, like a share revoke or a soft delete between the
	// authorization transaction and the write transaction; retargetAfterCheck moves it to another team instead.
	vanishAfterCheck, retargetAfterCheck bool
	team                                 uuid.UUID
	rows                                 map[issueviews.Key]issueviews.State
}

func newMemStore(views ...uuid.UUID) *memStore {
	m := &memStore{rows: map[issueviews.Key]issueviews.State{}}
	for _, v := range views {
		if m.views == nil {
			m.views = map[uuid.UUID]bool{}
		}
		m.views[v] = true
	}
	return m
}

func (m *memStore) ViewTeam(_ context.Context, _ db.Querier, k issueviews.Key) (uuid.UUID, error) {
	if m.views != nil && !m.views[k.View] {
		return uuid.Nil, issueviews.ErrViewNotFound
	}
	team := m.team
	if m.vanishAfterCheck {
		m.views = map[uuid.UUID]bool{}
	}
	if m.retargetAfterCheck {
		m.team = uuid.New()
	}
	return team, nil
}

// lock is the revalidation of the write transaction.
func (m *memStore) lock(k issueviews.Key, team uuid.UUID) error {
	if m.views != nil && !m.views[k.View] || m.team != team {
		return issueviews.ErrViewNotFound
	}
	return nil
}

func (m *memStore) Read(_ context.Context, _ db.Querier, k issueviews.Key) (issueviews.State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.rows[k]; ok {
		return s, nil
	}
	return issueviews.State{SavedViewID: k.View, Display: json.RawMessage("{}"), CollapsedGroups: []string{}}, nil
}

func (m *memStore) Replace(ctx context.Context, q db.Querier, k issueviews.Key, team uuid.UUID, in issueviews.PutInput) (issueviews.State, error) {
	if err := m.lock(k, team); err != nil {
		return issueviews.State{}, err
	}
	cur, _ := m.Read(ctx, q, k)
	m.mu.Lock()
	defer m.mu.Unlock()
	if in.Expected != nil && *in.Expected != cur.Version {
		return issueviews.State{}, &issueviews.ConflictError{Current: cur}
	}
	disp, _ := json.Marshal(in.Display)
	groups := in.CollapsedGroups
	if groups == nil {
		groups = []string{}
	}
	s := issueviews.State{SavedViewID: k.View, Display: disp, CollapsedGroups: groups, Version: cur.Version + 1}
	m.rows[k] = s
	return s, nil
}

func (m *memStore) Reset(_ context.Context, _ db.Querier, k issueviews.Key, team uuid.UUID) error {
	if err := m.lock(k, team); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rows, k)
	return nil
}
