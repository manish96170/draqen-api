package groups

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func uid(n byte) uuid.UUID { return uuid.UUID{15: n} }

var wsA, adm = uid(1), uid(11)

// fakeStore is an in-memory Store with the constraints the schema enforces.
type fakeStore struct {
	mu      sync.Mutex
	groups  map[uuid.UUID]*Group
	members map[uuid.UUID]map[uuid.UUID]string // group -> user -> member type
	users   map[uuid.UUID]MemberState
	assigns map[uuid.UUID][]uuid.UUID // group -> live assignment ids
	locks   []LockMode
}

func newStore() *fakeStore {
	return &fakeStore{groups: map[uuid.UUID]*Group{}, members: map[uuid.UUID]map[uuid.UUID]string{}, users: map[uuid.UUID]MemberState{}, assigns: map[uuid.UUID][]uuid.UUID{}}
}

func (f *fakeStore) user(n byte, typ string) uuid.UUID {
	f.users[uid(n)] = MemberState{UserID: uid(n), MemberType: typ, Status: "active"}
	return uid(n)
}

func (f *fakeStore) Get(_ context.Context, _ db.Querier, ws, id uuid.UUID, mode LockMode) (Group, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.locks = append(f.locks, mode)
	g, ok := f.groups[id]
	if !ok || g.WorkspaceID != ws {
		return Group{}, ErrNotFound
	}
	out := *g
	out.MemberCount = len(f.members[id])
	return out, nil
}

func (f *fakeStore) List(_ context.Context, _ db.Querier, ws uuid.UUID, in ListQuery, limit int) ([]Group, error) {
	var out []Group
	for _, g := range f.groups {
		g.SortKey = strings.ToLower(g.Name)
		after := in.After != nil && (g.SortKey < in.After.SortKey || g.SortKey == in.After.SortKey && string(g.ID[:]) <= string(in.After.ID[:]))
		if g.WorkspaceID == ws && !after && (in.IncludeArchived || g.ArchivedAt == nil) {
			out = append(out, *g)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SortKey < out[j].SortKey })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeStore) Insert(_ context.Context, _ db.Querier, g Group) error {
	for _, o := range f.groups {
		if o.ArchivedAt == nil && strings.EqualFold(o.Name, g.Name) {
			return ErrNameTaken
		}
	}
	g.CreatedAt = time.Unix(1, 0)
	f.groups[g.ID] = &g
	return nil
}

func (f *fakeStore) Update(_ context.Context, _ db.Querier, _, id uuid.UUID, version int, name string, desc *string) (bool, error) {
	g := f.groups[id]
	if g.Version != version {
		return false, nil
	}
	g.Name, g.Description, g.Version = name, desc, g.Version+1
	return true, nil
}

func (f *fakeStore) Archive(_ context.Context, _ db.Querier, _, id uuid.UUID) (bool, error) {
	g := f.groups[id]
	now := time.Unix(2, 0)
	g.ArchivedAt, g.Version = &now, g.Version+1
	return true, nil
}

func (f *fakeStore) LiveAssignments(_ context.Context, _ db.Querier, _, group uuid.UUID) (int, error) {
	return len(f.assigns[group]), nil
}

func (f *fakeStore) RevokeAssignments(_ context.Context, _ db.Querier, _, group uuid.UUID, _ *uuid.UUID) ([]uuid.UUID, error) {
	out := f.assigns[group]
	delete(f.assigns, group)
	return out, nil
}

func (f *fakeStore) DeleteMembers(_ context.Context, _ db.Querier, _, group uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for u := range f.members[group] {
		out = append(out, u)
	}
	delete(f.members, group)
	slices.SortFunc(out, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return out, nil
}

func (f *fakeStore) MemberStates(_ context.Context, _ db.Querier, _ uuid.UUID, users []uuid.UUID) ([]MemberState, error) {
	var out []MemberState
	for _, u := range users {
		if s, ok := f.users[u]; ok {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeStore) AddMembers(_ context.Context, _ db.Querier, _, group uuid.UUID, typ string, users []uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, u := range users {
		if f.members[group] == nil {
			f.members[group] = map[uuid.UUID]string{}
		}
		if _, in := f.members[group][u]; !in {
			f.members[group][u] = typ
			out = append(out, u)
		}
	}
	return out, nil
}

func (f *fakeStore) RemoveMember(_ context.Context, _ db.Querier, _, group, user uuid.UUID) (bool, error) {
	_, in := f.members[group][user]
	delete(f.members[group], user)
	return in, nil
}

func (f *fakeStore) ListMembers(context.Context, db.Querier, uuid.UUID, uuid.UUID, *uuid.UUID, int) ([]Member, error) {
	return nil, nil
}

// fakeGrants is a GrantChecker that refuses when deny is set.
type fakeGrants struct {
	deny  bool
	calls int
}

func (f *fakeGrants) CheckGroupGrants(context.Context, db.Querier, reqctx.Actor, uuid.UUID, uuid.UUID, []uuid.UUID) error {
	f.calls++
	if f.deny {
		return ErrEscalationForbidden
	}
	return nil
}
