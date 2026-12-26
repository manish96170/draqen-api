package cycles

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// IssueMover moves issues between cycles. It is the consumer-defined port of F11 section 2.1 (issues.port.BatchSetCycle); the issues module (F04, lane B)
// implements it: write issues.cycle_id, bump the version, write issue_events and stage issue.cycle_changed with the reason, all on tx. Only issues of
// the workspace whose cycle_id is still from are moved; the others come back in Failed (code not_in_cycle) and are never an error of the call. to nil
// clears the cycle. An error aborts the whole completion (the caller's transaction rolls back).
type IssueMover interface {
	BatchSetCycle(ctx context.Context, tx db.Tx, ws uuid.UUID, ids []uuid.UUID, from uuid.UUID, to *uuid.UUID, reason string, changeGroup uuid.UUID) (MoveResult, error)
}

// MoveResult is the outcome of one BatchSetCycle call.
type MoveResult struct {
	Moved  int
	Failed []MoveFailure
}

// MoveFailure is an issue that was not moved and why.
type MoveFailure struct {
	IssueID uuid.UUID
	Code    string
}

// RolloverJob is the payload of the planning.cycle_rollover job: the plan itself is in cycle_completion_items.
type RolloverJob struct {
	CycleID      uuid.UUID `json:"cycle_id"`
	CompletionID uuid.UUID `json:"completion_id"`
}

// RolloverEnqueuer queues the rollover job in the transaction of the completion (a rollback leaves no job).
type RolloverEnqueuer interface {
	Enqueue(ctx context.Context, tx db.Tx, ws uuid.UUID, p RolloverJob) (uuid.UUID, error)
}

// Completions is the table access of the preview and the completion. Every call runs on the querier of a tenant transaction.
type Completions interface {
	// Unfinished lists the issues of the cycle that are not completed or canceled, whoever may see them (the completion moves them all).
	Unfinished(ctx context.Context, q db.Querier, ws uuid.UUID, c Cycle, limit int) ([]UnfinishedIssue, error)
	// PreviewPage pages the unfinished issues under the viewer predicate (RULE-30).
	PreviewPage(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, c Cycle, first int, after string) (PreviewPage, error)
	// NextTarget is the first live, not completed cycle of the team that starts at or after the cooldown end of c; nil when none.
	NextTarget(ctx context.Context, q db.Querier, ws uuid.UUID, c Cycle) (*TargetCycle, error)
	// UnfinishedOf returns those of ids (at most MaxOverrides) that are unfinished issues of the cycle: the validation and the previous status of overrides.
	UnfinishedOf(ctx context.Context, q db.Querier, ws, cycle uuid.UUID, ids []uuid.UUID) ([]UnfinishedIssue, error)
	// InProgress reports whether a completion job of the cycle is running (a completion row whose summary has no v, and no undo).
	InProgress(ctx context.Context, q db.Querier, ws, cycle uuid.UUID) (bool, error)
	// Insert writes the completion and its items.
	Insert(ctx context.Context, q db.Querier, c NewCompletion, from uuid.UUID, items []CompletionItem) error
	// MarkCompleted sets completed_at and bumps the version when the cycle is at expected and not completed; ErrAlreadyCompleted otherwise.
	MarkCompleted(ctx context.Context, q db.Querier, ws, id uuid.UUID, expected int, at time.Time) error
}
