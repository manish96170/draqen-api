package engine

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Denial reasons of ChangeDecision.DenyReason and Move.Reason.
const (
	DenyStatusNotInWorkflow  = "status_not_in_workflow"
	DenyTransitionNotAllowed = "transition_not_allowed"
	DenyTransitionACL        = "transition_acl"
	DenyNotEnabledInTeam     = "not_enabled_in_team"
)

// Modes of workflow.transition_mode (RULE-8).
const (
	ModeStrict = "strict"
	ModeFree   = "free"
)

type WorkflowRef struct {
	WorkflowID uuid.UUID
	Epoch      int64 // config_epochs.workflow_epoch at load
}

// Binding is the team_issue_types row of a (team, type).
type Binding struct {
	WorkflowID uuid.UUID
	Enabled    bool
}

// Status is a live workflow status.
type Status struct {
	ID            uuid.UUID
	Category      string
	SystemKey     string
	IsDefault     bool
	SortKey       string
	Name          string
	CustomerLabel map[string]string
}

// ChangeInput is one status change or create. Before and After are the issue state handed to the gate matcher and requirement check
// (After = proposed state with the whole PATCH applied, RULE-15). The rest follows gates.Change.
type ChangeInput struct {
	Create              bool
	TeamID, IssueTypeID uuid.UUID
	IssueID             uuid.UUID // zero on create
	IssueKey            string
	FromStatusID        *uuid.UUID // nil on create
	ToStatusID          uuid.UUID
	Before, After       any
	// Changed lists the field keys the payload explicitly includes (nil unknown); set it together with Before on update, see gates.Change.
	Changed     []string
	NewComment  *gates.CommentInput
	Actor       reqctx.Actor
	RunAs       uuid.UUID // user a rule, git or macro actor runs as (RULE-18)
	Via         string
	Override    *gates.Override
	BypassGates bool
	Run         *gates.RunRef
	Chunk       int
	JobID       uuid.UUID
}

// ChangeDecision is the verdict. Allowed=false with DenyReason set is a workflow or ACL denial; Allowed=false with Failures is a gate or
// requirement failure. Outcome and Change are for gates.Reporter after the rollback and Outcome.Err for non-interactive callers.
type ChangeDecision struct {
	Allowed          bool
	DenyReason       string
	Failures         []gates.GateFailure
	Overridden       []uuid.UUID
	Bypassed         []uuid.UUID
	TransitionID     *uuid.UUID
	CanOverride      bool
	OverrideRejected string
	From             *uuid.UUID
	To               uuid.UUID
	Outcome          *gates.Outcome
	Change           *gates.Change
}

// Err is nil unless a non-interactive change failed a gate; the caller returns it so nothing is written (Q10).
func (d *ChangeDecision) Err(via string) error {
	if d == nil {
		return nil
	}
	return d.Outcome.Err(via)
}

// MovesInput asks which moves an actor has. FromStatusID is nil for a create picker.
type MovesInput struct {
	TeamID, IssueTypeID uuid.UUID
	FromStatusID        *uuid.UUID
	Actor               reqctx.Actor
	RunAs               uuid.UUID
}

// Move is one target status flagged allowed or denied (RULE-14). Reason is "", transition_not_allowed or transition_acl.
type Move struct {
	ToStatusID   uuid.UUID
	TransitionID *uuid.UUID
	Category     string
	Allowed      bool
	Reason       string
	Restricted   bool
}

// HiddenRow is one status_visibility row: the status is hidden for the subject.
type HiddenRow struct {
	StatusID uuid.UUID
	Subject  Subject
}
