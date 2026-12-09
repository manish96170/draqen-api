package issues

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// MockFields fails closed: every method without a hook returns ErrMockUnset.
type MockFields struct {
	Calls
	EffectiveFn func(ctx context.Context, q db.Querier, teamID uuid.UUID, typ *uuid.UUID) (*EffectiveFields, error)
	MissingFn   func(ctx context.Context, q db.Querier, in RequirementInput) ([]MissingField, error)
	DefaultsFn  func(ctx context.Context, q db.Querier, in DefaultsInput) (map[string][]byte, error)
}

var _ Fields = (*MockFields)(nil)

// Effective implements Fields.
func (m *MockFields) Effective(ctx context.Context, q db.Querier, team uuid.UUID, typ *uuid.UUID) (*EffectiveFields, error) {
	m.hit("Effective")
	if m.EffectiveFn == nil {
		return nil, ErrMockUnset
	}
	return m.EffectiveFn(ctx, q, team, typ)
}

// Missing implements Fields.
func (m *MockFields) Missing(ctx context.Context, q db.Querier, in RequirementInput) ([]MissingField, error) {
	m.hit("Missing")
	if m.MissingFn == nil {
		return nil, ErrMockUnset
	}
	return m.MissingFn(ctx, q, in)
}

// Defaults implements Fields.
func (m *MockFields) Defaults(ctx context.Context, q db.Querier, in DefaultsInput) (map[string][]byte, error) {
	m.hit("Defaults")
	if m.DefaultsFn == nil {
		return nil, ErrMockUnset
	}
	return m.DefaultsFn(ctx, q, in)
}

// MockSLA records the inputs of Recompute. Without a hook it is a no-op, like the real engine when service_desk is off.
type MockSLA struct {
	Calls
	RecomputeFn func(ctx context.Context, tx db.Tx, in SLARecomputeInput) error
}

var _ SLA = (*MockSLA)(nil)

// Recompute implements SLA.
func (m *MockSLA) Recompute(ctx context.Context, tx db.Tx, in SLARecomputeInput) error {
	m.hit("Recompute")
	if m.RecomputeFn == nil {
		return nil
	}
	return m.RecomputeFn(ctx, tx, in)
}

// MockSecurity fails closed: RowVisible without a hook reports not visible with ErrMockUnset.
type MockSecurity struct {
	Calls
	DefaultFn func(ctx context.Context, tx db.Tx, in LevelDefaultInput) (*uuid.UUID, *Warning, error)
	AssignFn  func(ctx context.Context, tx db.Tx, in AssignInput) (AssignResult, error)
	VisibleFn func(ctx context.Context, tx db.Tx, a reqctx.Actor, issueID uuid.UUID) (bool, error)
}

var _ Security = (*MockSecurity)(nil)

// DefaultFor implements Security.
func (m *MockSecurity) DefaultFor(ctx context.Context, tx db.Tx, in LevelDefaultInput) (*uuid.UUID, *Warning, error) {
	m.hit("DefaultFor")
	if m.DefaultFn == nil {
		return nil, nil, ErrMockUnset
	}
	return m.DefaultFn(ctx, tx, in)
}

// Assign implements Security.
func (m *MockSecurity) Assign(ctx context.Context, tx db.Tx, in AssignInput) (AssignResult, error) {
	m.hit("Assign")
	if m.AssignFn == nil {
		return AssignResult{}, ErrMockUnset
	}
	return m.AssignFn(ctx, tx, in)
}

// RowVisible implements Security.
func (m *MockSecurity) RowVisible(ctx context.Context, tx db.Tx, a reqctx.Actor, issueID uuid.UUID) (bool, error) {
	m.hit("RowVisible")
	if m.VisibleFn == nil {
		return false, ErrMockUnset
	}
	return m.VisibleFn(ctx, tx, a, issueID)
}
