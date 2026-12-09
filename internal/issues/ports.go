package issues

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/richtext"
)

// Interfaces this module consumes (F04 section 2.1). The sibling modules that own them are still stubs, so F04 declares the narrow
// shape it calls and adapts in this one file when the owner lands. Where the owner exists (authz, richtext) the real types are used and
// a compile-time assertion pins the match. DTOs are in ports_types.go; mocks are in ports_mock.go.

// Authorizer is the part of authz.Authorizer the issues module calls.
type Authorizer interface {
	Can(ctx context.Context, actor reqctx.Actor, atom string, res authz.Scope) (authz.Decision, error)
	Require(ctx context.Context, actor reqctx.Actor, atom string, res authz.Scope, hide bool) error
	Plan(ctx context.Context, actor reqctx.Actor, atom string) (authz.Plan, error)
}

var _ Authorizer = authz.Authorizer(nil)

// Gates is the F06 workflow engine and gate contract for create, update, batch, move and duplicate. CheckChange is a pure read that runs
// inside the write transaction after all writes of the request; Allowed=false with Failures rolls back (422 gate_failed).
type Gates interface {
	ResolveWorkflow(ctx context.Context, q db.Querier, teamID, issueTypeID uuid.UUID) (WorkflowRef, error)
	InitialStatus(ctx context.Context, q db.Querier, wf WorkflowRef) (Status, error)
	CheckChange(ctx context.Context, q db.Querier, in ChangeInput) (*ChangeDecision, error)
	AllowedMoves(ctx context.Context, q db.Querier, in MovesInput) ([]Move, error)
	HiddenStatusIDs(ctx context.Context, q db.Querier, actor reqctx.Actor, teamID uuid.UUID) (map[uuid.UUID]struct{}, error)
}

// Fields is the F06 field configuration. F04 keeps structural validation; it delegates only requirement checks and defaults.
type Fields interface {
	Effective(ctx context.Context, q db.Querier, teamID uuid.UUID, issueTypeID *uuid.UUID) (*EffectiveFields, error)
	Missing(ctx context.Context, q db.Querier, in RequirementInput) ([]MissingField, error)
	Defaults(ctx context.Context, q db.Querier, in DefaultsInput) (map[string][]byte, error)
}

// SLA is the F15 recompute hook, called inside the create, update, move and merge transaction. It is a no-op when the service_desk
// entitlement is off.
type SLA interface {
	Recompute(ctx context.Context, tx db.Tx, in SLARecomputeInput) error
}

// Security is the S1 security-level service. F04 owns the issue write and S1 owns the level logic.
type Security interface {
	DefaultFor(ctx context.Context, tx db.Tx, in LevelDefaultInput) (levelID *uuid.UUID, warn *Warning, err error)
	Assign(ctx context.Context, tx db.Tx, in AssignInput) (AssignResult, error)
	RowVisible(ctx context.Context, tx db.Tx, actor reqctx.Actor, issueID uuid.UUID) (bool, error)
}

// RichText normalises a rich-text field before the transaction opens (ADR-007, F05 section 2).
type RichText interface {
	Normalize(in []byte, o richtext.Options) (richtext.Derived, error)
}

// RichTextFunc adapts a function such as richtext.Normalize to RichText.
type RichTextFunc func(in []byte, o richtext.Options) (richtext.Derived, error)

// Normalize calls f.
func (f RichTextFunc) Normalize(in []byte, o richtext.Options) (richtext.Derived, error) {
	return f(in, o)
}

// DefaultRichText is the production RichText.
var DefaultRichText RichText = RichTextFunc(richtext.Normalize)
