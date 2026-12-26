// kb:authoring

package article

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// DueRef names one article whose scheduled publication has come (planning.claim_due_kb_publications).
type DueRef struct{ WS, ID uuid.UUID }

// ScheduleState is the retry state of a schedule (migration 20261226120000), read on the locked row.
type ScheduleState struct {
	By       *uuid.UUID
	Attempts int
	FirstDue *time.Time
}

// ReviewDueRow is a published article whose review date has passed.
type ReviewDueRow struct {
	ID      uuid.UUID
	OwnerID *uuid.UUID
	DueAt   time.Time
}

// JobStore is the table access of the due jobs. The claim runs on a system transaction, everything else on the tenant transaction of one article.
type JobStore interface {
	// Claim lists up to limit due schedules, oldest first. It takes no lock and has no backoff: the per-article locked re-check decides.
	Claim(ctx context.Context, q db.Querier, limit int) ([]DueRef, error)
	ScheduleState(ctx context.Context, q db.Querier, ws, id uuid.UUID) (ScheduleState, error)
	// RetryLater moves the schedule to at and records the failed attempts (the schedule stays; the claim finds it again once due).
	RetryLater(ctx context.Context, q db.Querier, ws, id uuid.UUID, at time.Time, attempts int) (int, error)
	// ReviewDue pages published articles with review_due_at <= now after the keyset position (at, id).
	ReviewDue(ctx context.Context, q db.Querier, ws uuid.UUID, now, after time.Time, afterID uuid.UUID, limit int) ([]ReviewDueRow, error)
	// ReviewDueShare re-reads one article with a share lock; found is false when it is gone, deleted or no longer published.
	ReviewDueShare(ctx context.Context, q db.Querier, ws, id uuid.UUID) (row ReviewDueRow, found bool, err error)
}
