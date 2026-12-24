package issues

import (
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// WorkflowRef names the workflow of a team and issue type.
type WorkflowRef struct {
	ID, TeamID, IssueTypeID uuid.UUID
}

// Status is one workflow status.
type Status struct {
	ID        uuid.UUID
	Category  string
	SystemKey string
}

// IssueState is the part of an issue the gate check reads.
type IssueState struct {
	StatusID   uuid.UUID
	AssigneeID *uuid.UUID
	Fields     map[string][]byte
}

// ChangeInput is the gate call of F06 section 2.2. After carries the whole request applied. Via is one of ui, drag, api, bulk, rule,
// git, macro, import. BypassGates is for the bulk writer only.
type ChangeInput struct {
	Create                       bool
	TeamID, IssueTypeID, IssueID uuid.UUID
	FromStatusID                 *uuid.UUID
	ToStatusID                   uuid.UUID
	Before, After                IssueState
	// Changed lists field keys explicitly present in the update or transition payload, including null and empty values. Updates must
	// supply a non-nil slice (empty when no fields were included); nil means unknown. On create it is nil. When field requirements are
	// evaluated, unknown Changed keeps that check strict; the current workflow engine skips evaluation for same-status updates.
	// Built-ins may use payload aliases or registry keys. Custom keys use a field ID or a custom-prefixed slug; preserve IDs for the field
	// resolver, rather than normalizing them with NormalizeKeys alone. An unresolved custom reference is unknown to the requirement check.
	// Before is value-typed: an adapter must not treat a zero value as proof that the previous state was known.
	Changed             []string
	Actor               reqctx.Actor
	Via, OverrideReason string
	BypassGates         bool
}

// GateFailure is one failed gate.
type GateFailure struct {
	GateID uuid.UUID
	Type   string
	Reason string
}

// ChangeDecision is the gate outcome. DenyReason is "", status_not_in_workflow, transition_not_allowed or transition_acl.
type ChangeDecision struct {
	Allowed      bool
	DenyReason   string
	Failures     []GateFailure
	Overridden   []uuid.UUID
	TransitionID *uuid.UUID
}

// MovesInput asks which transitions an actor may take.
type MovesInput struct {
	TeamID, IssueTypeID, IssueID uuid.UUID
	Actor                        reqctx.Actor
}

// Move is one allowed transition.
type Move struct {
	ToStatusID   uuid.UUID
	TransitionID *uuid.UUID
}

// EffectiveFields is the resolved field configuration of a team and issue type.
type EffectiveFields struct {
	Epoch  int64
	Fields []string
}

// RequirementInput feeds the requirement check (required always, on_create or on_transition).
type RequirementInput struct {
	TeamID, IssueTypeID uuid.UUID
	Create              bool
	ToStatusID          *uuid.UUID
	State               IssueState
}

// MissingField is a required field that has no value.
type MissingField struct {
	Key, Rule string
}

// DefaultsInput feeds the default resolution (static, current_user, team_default, role_default).
type DefaultsInput struct {
	TeamID, IssueTypeID uuid.UUID
	Actor               reqctx.Actor
}

// SLARecomputeInput is the F15 recompute call. Cause is created, status, priority, type, team, customer, labels, comment, deleted,
// restored or triage.
type SLARecomputeInput struct {
	IssueID uuid.UUID
	Cause   string
	At      time.Time
}

// LevelDefaultInput asks for the default security level of a new issue (S1 order: parent, explicit, default rule).
type LevelDefaultInput struct {
	TeamID, ProjectID, IssueTypeID uuid.UUID
	ParentID, ExplicitLevelID      *uuid.UUID
	Actor                          reqctx.Actor
}

// Warning is a non-fatal outcome of a level default.
type Warning struct{ Code string }

// AssignInput sets a level in the caller's transaction.
type AssignInput struct {
	IssueID uuid.UUID
	LevelID *uuid.UUID
	Cascade bool
	Reason  string
	Via     string
	Actor   reqctx.Actor
}

// AssignResult reports the cascade of an assign.
type AssignResult struct {
	Changed  bool
	Cascaded int
	JobID    *uuid.UUID
}
