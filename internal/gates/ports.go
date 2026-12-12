package gates

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Evaluator is what the issue write path (F04) and workflow.Engine.CheckChange call inside the write transaction. It writes only the audit events of an applied override or bypass, through the same tx (see Service.Evaluate).
type Evaluator interface {
	Evaluate(ctx context.Context, tx db.Tx, ch *Change) (*Outcome, error)
}

// Loader reads the edge (from,to) and the wildcard edge (NULL,to) with their gates, enabled gates only (RULE-16). PgLoader is the implementation.
type Loader interface {
	Load(ctx context.Context, q db.Querier, ws, workflowID uuid.UUID, from *uuid.UUID, to uuid.UUID) (exact, wild *EdgeGates, err error)
}

// Matcher is filter.Match of F07 (when_filter against the After state).
type Matcher interface {
	Match(ctx context.Context, filter json.RawMessage, after any) (bool, error)
}

// Policy answers the atom checks. AuthzPolicy is the implementation.
type Policy interface {
	CanOverride(ctx context.Context, q db.Querier, actor reqctx.Actor, team uuid.UUID) (bool, error)
	// CanBypass is true only with the import.bypass_gates atom AND an active import bypass grant covering the team (RULE-24).
	// It returns the grant id for the gate.bypass_recorded row.
	CanBypass(ctx context.Context, q db.Querier, actor reqctx.Actor, team uuid.UUID) (grant uuid.UUID, ok bool, err error)
}

// GitLinkRef is one git link of an issue (F20 GitLinkReader).
type GitLinkRef struct{ Kind, Provider, State string }

// GitLinks is the F20 git.GitLinkReader subset used by pr_merged: merged links of the given providers (all when empty) and the open PR count.
type GitLinks interface {
	MergedPRs(ctx context.Context, ws, issue uuid.UUID, providers []string) ([]GitLinkRef, error)
	// OpenPRCount counts open links of the given kinds and providers only (all when empty): an unrelated open link never fails the gate (RULE-19).
	OpenPRCount(ctx context.Context, ws, issue uuid.UUID, kinds, providers []string) (int, error)
}

// RecentComment is a pre-existing comment by the user (comment_required with must_be_new_in_this_change=false).
type RecentComment struct{ PlainLen int }

// Comments finds the newest comment of visibility by user on the issue created at or after since; "any" matches both visibilities.
type Comments interface {
	Recent(ctx context.Context, q db.Querier, ws, issue, user uuid.UUID, visibility string, since time.Time) (*RecentComment, error)
}

// RunLog records a failed gate of a non-interactive run (Q10). It must write in its own transaction: the caller's one is rolled back.
type RunLog interface {
	RecordGateFailure(ctx context.Context, run RunRef, via string, failures []GateFailure) error
}

// BypassGrants reports an active import bypass grant covering the team (F21 section 17, RULE-24).
type BypassGrants interface {
	Active(ctx context.Context, q db.Querier, team uuid.UUID) (grant uuid.UUID, ok bool, err error)
}

// Deps are the ports the launch gate types use.
type Deps struct {
	GitLinks GitLinks
	Comments Comments
	Values   FieldValues
}

// FieldValues reads one field of the After state for the required_fields gate. Empty is RULE-17: null, empty string or empty array; false is a
// value. A field the resolver does not know is an error, so the gate fails closed.
type FieldValues interface {
	Empty(ctx context.Context, after any, field string) (bool, error)
}

// FieldRequirements is the field-config requirement check of F06b (fieldcfg.Missing: on_create, on_transition, always) for the change.
type FieldRequirements interface {
	Missing(ctx context.Context, q db.Querier, ch *Change) ([]Missing, error)
}
