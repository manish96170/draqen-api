package rebind

import (
	"github.com/google/uuid"
)

const (
	// Kind is the job kind (seeded in job_kinds, event kind workflow_rebind).
	Kind = "workflow.rebind_run"
	// Via is the origin recorded on every move of the job.
	Via = "workflow_rebind"
	// BatchSize is the number of issues one transaction moves.
	BatchSize = 500
)

// Basis values of a StatusPair (contract StatusPair.basis).
const (
	BasisSameName = "same_name"
	BasisSameCat  = "same_category"
	BasisDefault  = "default_fallback"
	BasisManual   = "manual"
)

// Pair maps a status of the old workflow to a status of the new one.
type Pair struct {
	From  uuid.UUID `json:"from_status_id"`
	To    uuid.UUID `json:"to_status_id"`
	Basis string    `json:"basis"`
}

// Payload is the job payload: everything the job needs, so a retry after a crash resumes from the database state alone.
type Payload struct {
	TeamID         uuid.UUID `json:"team_id"`
	IssueTypeID    uuid.UUID `json:"issue_type_id"`
	FromWorkflowID uuid.UUID `json:"from_workflow_id"`
	ToWorkflowID   uuid.UUID `json:"to_workflow_id"`
	Mapping        []Pair    `json:"mapping"`
}

func (p Payload) valid() bool {
	return p.TeamID != uuid.Nil && p.IssueTypeID != uuid.Nil && p.FromWorkflowID != uuid.Nil && p.ToWorkflowID != uuid.Nil &&
		p.FromWorkflowID != p.ToWorkflowID
}

// Binding is a team_issue_types row.
type Binding struct {
	IssueTypeID       uuid.UUID
	WorkflowID        uuid.UUID
	Enabled           bool
	Position          int
	DefaultTemplateID *uuid.UUID
	SLAPolicyID       *uuid.UUID
	Version           int
}

// Issue is one issue to move: its id and current status.
type Issue struct{ ID, StatusID uuid.UUID }
