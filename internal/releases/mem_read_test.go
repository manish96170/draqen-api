package releases_test

import (
	"context"
	"sort"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
	"github.com/manish96170/draqen-api/internal/releases"
)

func (m *memStore) List(_ context.Context, _ db.Querier, ws uuid.UUID, in releases.ListQuery) (releases.Page[releases.Version], error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastFirst = in.First
	var all []releases.Version
	for _, v := range m.rows {
		hidden := v.TeamID != nil && m.private[*v.TeamID] && in.Viewer != nil
		if v.WorkspaceID == ws && v.DeletedAt == nil && !hidden && (in.IncludeArchived || v.ArchivedAt == nil) {
			all = append(all, v)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].SortKey < all[j].SortKey })
	return releases.Page[releases.Version]{Nodes: all}, nil
}

func (m *memStore) ScopeMismatches(_ context.Context, _ db.Querier, ws, issue uuid.UUID, ids []uuid.UUID) (int, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	bad, found := 0, 0
	for _, id := range ids {
		v, err := m.get(ws, id)
		if err != nil {
			continue
		}
		found++
		if is, ok := m.issues[issue]; ok && !releases.ScopeContains(v, is.team, is.proj) {
			bad++
		}
	}
	return bad, found, nil
}

func (m *memStore) TeamVisible(_ context.Context, _ db.Querier, _, _, team uuid.UUID) (bool, error) {
	return !m.private[team], nil
}

func (m *memStore) ListIssues(_ context.Context, _ db.Querier, _ visibility.Composer, _ reqctx.Actor, in releases.IssuesQuery) (releases.Page[releases.IssueRow], error) {
	m.lastFirst = in.First
	return releases.Page[releases.IssueRow]{}, nil
}

func (m *memStore) LiveCounts(context.Context, db.Querier, visibility.Composer, reqctx.Actor, uuid.UUID) (releases.Counters, error) {
	return releases.Counters{}, nil
}
