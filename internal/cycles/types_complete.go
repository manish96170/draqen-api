package cycles

import (
	"time"

	"github.com/google/uuid"
)

// Action is what happens to one unfinished issue when its cycle completes (RULE-9, contract CycleRolloverAction).
type Action string

const (
	ActionRollover Action = "rollover"
	ActionBacklog  Action = "backlog"
	ActionKeep     Action = "keep"
)

// Valid reports whether a is one of the three actions.
func (a Action) Valid() bool { return a == ActionRollover || a == ActionBacklog || a == ActionKeep }

const (
	// SyncLimit is the most unfinished issues a completion moves inside the request; above it completion is a job (RULE-11).
	SyncLimit = 200
	// ProbeLimit is the most unfinished issues Complete reads: SyncLimit+1 decide sync or job, whatever the size of the cycle.
	ProbeLimit = SyncLimit + 1
	// MaxOverrides is the contract bound of overrides (CycleCompleteRequest).
	MaxOverrides = 5000
	// UndoWindow is how long a completion can be undone (RULE-12).
	UndoWindow = 24 * time.Hour
	// KindRollover is the job kind of a completion above SyncLimit (job_kinds, queue jobs-bulk).
	KindRollover = "planning.cycle_rollover"
	// ReasonRollover is the reason the mover records on issue.cycle_changed.
	ReasonRollover = "rollover"
	// DefaultPreviewSize is the default page of the completion preview (contract: first 1..250, default 100); the workspace cap clamps it.
	DefaultPreviewSize = 100
)

// UnfinishedIssue is an issue of the cycle whose status category is neither completed nor canceled.
type UnfinishedIssue struct{ ID, StatusID uuid.UUID }

// TargetCycle is the cycle unfinished issues roll into.
type TargetCycle struct {
	ID       uuid.UUID
	Number   int
	StartsAt time.Time
}

// PreviewIssue is one unfinished issue of the preview page.
type PreviewIssue struct {
	ID             uuid.UUID
	Identifier     string
	Title          string
	StatusID       uuid.UUID
	StatusCategory string
	Estimate       *float64
	AssigneeIDs    []uuid.UUID
	sortKey        string
}

// PreviewPage is one keyset page of unfinished issues the viewer may see, with the count of all of them.
type PreviewPage struct {
	Issues    []PreviewIssue
	Total     int
	EndCursor string
	HasNext   bool
}

// Preview is the answer of CompletePreview.
type Preview struct {
	CycleID uuid.UUID
	PreviewPage
	Target     *TargetCycle
	WillCreate bool
	Default    Action
}

// Summary is the cycle.completed summary (schema v 1); it is the summary of the completion row.
type Summary struct {
	V              int     `json:"v"`
	Completed      int     `json:"completed"`
	RolledOver     int     `json:"rolled_over"`
	MovedToBacklog int     `json:"moved_to_backlog"`
	Kept           int     `json:"kept"`
	ScopeAdded     int     `json:"scope_added"`
	ScopeRemoved   int     `json:"scope_removed"`
	Velocity       float64 `json:"velocity"`
}

// CompleteInput is a completion request: the default action, per-issue overrides and the target of the rollover (nil: the next cycle of the team).
type CompleteInput struct {
	DefaultAction    Action
	Overrides        map[uuid.UUID]Action
	TargetCycleID    *uuid.UUID
	CreateReviewNote bool
}

// JobRef names the rollover job of an asynchronous completion.
type JobRef struct {
	ID   uuid.UUID
	Kind string
}

// CompleteResult is a completion. Job is set (and Summary empty) when the completion runs as a job.
type CompleteResult struct {
	Cycle     Cycle
	Summary   Summary
	UndoUntil time.Time
	Failed    []MoveFailure
	Job       *JobRef
}

// NewCompletion is the cycle_completions row to insert; Summary is its JSON ('{}' while a job runs).
type NewCompletion struct {
	ID, WorkspaceID, CycleID uuid.UUID
	Mode                     string
	CompletedBy              *uuid.UUID
	Summary                  string
	Target                   *uuid.UUID
	UndoUntil                time.Time
}

// CompletionItem is one cycle_completion_items row: the decision for one issue. To is Nil when the issue leaves for the backlog or stays.
type CompletionItem struct {
	IssueID, PrevStatus uuid.UUID
	Action              Action
	To                  uuid.UUID
}
