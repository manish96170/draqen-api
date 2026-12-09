package issues

import (
	"context"
	"errors"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// ErrMockUnset is returned by a mock method whose hook is not set. The mocks fail closed: an unconfigured port never grants, allows or
// returns data. They hold no database and no clock, are safe for concurrent use and count calls per method.

var ErrMockUnset = errors.New("issues: mock hook not set")

// Calls counts the calls of the methods of one mock.
type Calls struct {
	mu sync.Mutex
	n  map[string]int
}

func (c *Calls) hit(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n == nil {
		c.n = map[string]int{}
	}
	c.n[name]++
}

// Count returns how many times method name was called.
func (c *Calls) Count(name string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n[name]
}

// MockAuthorizer denies by default (reason no_grant). A test grants through CanFn, which also feeds Require; the mock never builds an
// allow decision itself.
type MockAuthorizer struct {
	Calls
	CanFn     func(ctx context.Context, actor reqctx.Actor, atom string, res authz.Scope) (authz.Decision, error)
	RequireFn func(ctx context.Context, actor reqctx.Actor, atom string, res authz.Scope, hide bool) error
	PlanFn    func(ctx context.Context, actor reqctx.Actor, atom string) (authz.Plan, error)
}

var _ Authorizer = (*MockAuthorizer)(nil)

// Can implements Authorizer.
func (m *MockAuthorizer) Can(ctx context.Context, a reqctx.Actor, atom string, res authz.Scope) (authz.Decision, error) {
	m.hit("Can")
	return m.decide(ctx, a, atom, res)
}

func (m *MockAuthorizer) decide(ctx context.Context, a reqctx.Actor, atom string, res authz.Scope) (authz.Decision, error) {
	if m.CanFn != nil {
		return m.CanFn(ctx, a, atom, res)
	}
	return authz.Decision{Reason: "no_grant"}, nil
}

// Require implements Authorizer.
func (m *MockAuthorizer) Require(ctx context.Context, a reqctx.Actor, atom string, res authz.Scope, hide bool) error {
	m.hit("Require")
	if m.RequireFn != nil {
		return m.RequireFn(ctx, a, atom, res, hide)
	}
	d, err := m.decide(ctx, a, atom, res)
	if err != nil {
		return err
	}
	if d.Allow {
		return nil
	}
	return apperr.Forbidden(d)
}

// Plan implements Authorizer.
func (m *MockAuthorizer) Plan(ctx context.Context, a reqctx.Actor, atom string) (authz.Plan, error) {
	m.hit("Plan")
	if m.PlanFn != nil {
		return m.PlanFn(ctx, a, atom)
	}
	return nil, ErrMockUnset
}

// MockGates fails closed: CheckChange without a hook returns ErrMockUnset, never Allowed.
type MockGates struct {
	Calls
	ResolveFn func(ctx context.Context, q db.Querier, teamID, issueTypeID uuid.UUID) (WorkflowRef, error)
	InitialFn func(ctx context.Context, q db.Querier, wf WorkflowRef) (Status, error)
	CheckFn   func(ctx context.Context, q db.Querier, in ChangeInput) (*ChangeDecision, error)
	MovesFn   func(ctx context.Context, q db.Querier, in MovesInput) ([]Move, error)
	HiddenFn  func(ctx context.Context, q db.Querier, a reqctx.Actor, teamID uuid.UUID) (map[uuid.UUID]struct{}, error)
}

var _ Gates = (*MockGates)(nil)

// ResolveWorkflow implements Gates.
func (m *MockGates) ResolveWorkflow(ctx context.Context, q db.Querier, team, typ uuid.UUID) (WorkflowRef, error) {
	m.hit("ResolveWorkflow")
	if m.ResolveFn == nil {
		return WorkflowRef{}, ErrMockUnset
	}
	return m.ResolveFn(ctx, q, team, typ)
}

// InitialStatus implements Gates.
func (m *MockGates) InitialStatus(ctx context.Context, q db.Querier, wf WorkflowRef) (Status, error) {
	m.hit("InitialStatus")
	if m.InitialFn == nil {
		return Status{}, ErrMockUnset
	}
	return m.InitialFn(ctx, q, wf)
}

// CheckChange implements Gates.
func (m *MockGates) CheckChange(ctx context.Context, q db.Querier, in ChangeInput) (*ChangeDecision, error) {
	m.hit("CheckChange")
	if m.CheckFn == nil {
		return nil, ErrMockUnset
	}
	return m.CheckFn(ctx, q, in)
}

// AllowedMoves implements Gates.
func (m *MockGates) AllowedMoves(ctx context.Context, q db.Querier, in MovesInput) ([]Move, error) {
	m.hit("AllowedMoves")
	if m.MovesFn == nil {
		return nil, ErrMockUnset
	}
	return m.MovesFn(ctx, q, in)
}

// HiddenStatusIDs implements Gates.
func (m *MockGates) HiddenStatusIDs(ctx context.Context, q db.Querier, a reqctx.Actor, team uuid.UUID) (map[uuid.UUID]struct{}, error) {
	m.hit("HiddenStatusIDs")
	if m.HiddenFn == nil {
		return nil, ErrMockUnset
	}
	return m.HiddenFn(ctx, q, a, team)
}
