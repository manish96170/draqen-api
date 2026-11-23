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

// Authenticator answers by the Authorization value: an unknown value is "unauthenticated". SetErr makes every call fail.
// Safe for concurrent use.
type Authenticator struct {
	mu      sync.Mutex
	results map[string]router.AuthResult
	err     error
	calls   []router.AuthRequest
}

func (a *Authenticator) Set(authorization string, r router.AuthResult) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.results == nil {
		a.results = map[string]router.AuthResult{}
	}
	a.results[authorization] = cloneResult(r)
}

// SetErr makes every call fail with err (nil clears it).
func (a *Authenticator) SetErr(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.err = err
}

func (a *Authenticator) Authenticate(_ context.Context, r router.AuthRequest) (router.AuthResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls = append(a.calls, r)
	if a.err != nil {
		return router.AuthResult{}, a.err
	}
	if res, ok := a.results[r.Authorization]; ok {
		return cloneResult(res), nil
	}
	return router.AuthResult{Status: "unauthenticated"}, nil
}

// Calls returns a copy of the requests seen.
func (a *Authenticator) Calls() []router.AuthRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]router.AuthRequest(nil), a.calls...)
}

// WorkspaceResolver resolves a slug or uuid string. Unknown refs return tenancy.ErrWorkspaceNotFound. SetErr overrides.
type WorkspaceResolver struct {
	mu    sync.Mutex
	byRef map[string]identity.Workspace
	err   error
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
	if w.err != nil {
		return identity.Workspace{}, w.err
	}
	if ws, ok := w.byRef[ref]; ok {
		return ws, nil
	}
	return identity.Workspace{}, tenancy.ErrWorkspaceNotFound
}

// SetErr makes every Resolve fail with err (nil clears it).
func (w *WorkspaceResolver) SetErr(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.err = err
}

func (w *WorkspaceResolver) Calls() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.calls
}

// MemberLookup returns the stored membership or tenancy.ErrNotMember. SetErr overrides.
type MemberLookup struct {
	mu  sync.Mutex
	m   map[[2]uuid.UUID]identity.Membership
	err error
}

func (l *MemberLookup) Add(m identity.Membership) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[[2]uuid.UUID]identity.Membership{}
	}
	l.m[[2]uuid.UUID{m.WorkspaceID, m.UserID}] = cloneMember(m)
}

// SetErr makes every Member call fail with err (nil clears it).
func (l *MemberLookup) SetErr(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.err = err
}

func (l *MemberLookup) Member(_ context.Context, ws, user uuid.UUID) (identity.Membership, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != nil {
		return identity.Membership{}, l.err
	}
	if m, ok := l.m[[2]uuid.UUID{ws, user}]; ok {
		return cloneMember(m), nil
	}
	return identity.Membership{}, tenancy.ErrNotMember
}
