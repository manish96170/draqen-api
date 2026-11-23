package testkit

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

var (
	_ router.Authenticator      = (*Authenticator)(nil)
	_ tenancy.WorkspaceResolver = (*WorkspaceResolver)(nil)
	_ tenancy.MemberLookup      = (*MemberLookup)(nil)
)

// Authenticator answers by the Authorization value: an unknown value is "unauthenticated". Err, when set, is returned for every call.
// Safe for concurrent use.
type Authenticator struct {
	mu      sync.Mutex
	results map[string]router.AuthResult
	Err     error
	calls   []router.AuthRequest
}

func (a *Authenticator) Set(authorization string, r router.AuthResult) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.results == nil {
		a.results = map[string]router.AuthResult{}
	}
	a.results[authorization] = r
}

func (a *Authenticator) Authenticate(_ context.Context, r router.AuthRequest) (router.AuthResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls = append(a.calls, r)
	if a.Err != nil {
		return router.AuthResult{}, a.Err
	}
	if res, ok := a.results[r.Authorization]; ok {
		return res, nil
	}
	return router.AuthResult{Status: "unauthenticated"}, nil
}

// Calls returns a copy of the requests seen.
func (a *Authenticator) Calls() []router.AuthRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]router.AuthRequest(nil), a.calls...)
}

// WorkspaceResolver resolves a slug or uuid string. Unknown refs return tenancy.ErrWorkspaceNotFound. Err overrides.
type WorkspaceResolver struct {
	mu    sync.Mutex
	byRef map[string]identity.Workspace
	Err   error
	calls int
}

func (w *WorkspaceResolver) Add(ws identity.Workspace) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.byRef == nil {
		w.byRef = map[string]identity.Workspace{}
	}
	w.byRef[ws.Slug], w.byRef[ws.ID.String()] = ws, ws
}

func (w *WorkspaceResolver) Resolve(_ context.Context, ref string) (identity.Workspace, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls++
	if w.Err != nil {
		return identity.Workspace{}, w.Err
	}
	if ws, ok := w.byRef[ref]; ok {
		return ws, nil
	}
	return identity.Workspace{}, tenancy.ErrWorkspaceNotFound
}

func (w *WorkspaceResolver) Calls() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.calls
}

// MemberLookup returns the stored membership or tenancy.ErrNotMember. Err overrides.
type MemberLookup struct {
	mu  sync.Mutex
	m   map[[2]uuid.UUID]identity.Membership
	Err error
}

func (l *MemberLookup) Add(m identity.Membership) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[[2]uuid.UUID]identity.Membership{}
	}
	l.m[[2]uuid.UUID{m.WorkspaceID, m.UserID}] = m
}

func (l *MemberLookup) Member(_ context.Context, ws, user uuid.UUID) (identity.Membership, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.Err != nil {
		return identity.Membership{}, l.Err
	}
	if m, ok := l.m[[2]uuid.UUID{ws, user}]; ok {
		return m, nil
	}
	return identity.Membership{}, tenancy.ErrNotMember
}
