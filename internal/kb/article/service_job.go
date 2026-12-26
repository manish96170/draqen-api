// kb:authoring

package article

import (
	"context"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// Job kinds. The seeded job_kinds rows are kb.publish_scheduled (inline, every minute) and kb.review_due (daily); the docs (F13 events addendum)
// call them kb.publish_due and kb.review_due_scan. The names differ: reconciling them, the tick that enqueues the jobs (tick-expiry, tick-daily) and the
// registration belong to lane A, so nothing here is wired and the seeds are not touched. The code uses the seeded names.
const (
	PublishDueKind = "kb.publish_scheduled"
	ReviewDueKind  = "kb.review_due"
)

// Reasons of kb_article.publish_failed. The catalogue enum has seven values (audience_exceeds_category, empty_body, machine_translation_unreviewed,
// review_required, entitlement_missing, category_missing, slug_conflict); none fits "the member who scheduled lost kb.publish, is gone or is unknown"
// (permission_lost) or "retries used up, unknown gate, disabled setting" (internal_error), and mapping them to a gate reason would tell the owner
// a false cause. They are kept and listed for the docs follow-up (F13 events addendum enum). A removed member is a status change of
// workspace_members (the foreign key of scheduled_by_id is NO ACTION: a hard delete is refused, never cascades), so the permission check sees
// "not active" and fails closed. Rows scheduled before scheduled_by_id existed have NULL there and cannot be backfilled (no user to name): the
// job fails them closed as permission_lost; the spec's fallback to the article owner is not used.
const (
	ReasonPermissionLost = "permission_lost"
	ReasonInternalError  = "internal_error"
)

// DueJobs are the two due jobs of the knowledge base: the scheduled publication (RULE-7, 8.2) and the review-due scan. Not registered
// anywhere: lane A calls Register at start-up.
type DueJobs struct {
	Svc *Service
	// Batch is the articles one claim reads (kb job batch setting, KB-28 not seeded: 50). MaxBatches bounds a run (4).
	Batch, MaxBatches int
	// Backoff is the wait after the 1st, 2nd ... transient failure; the failure after the last one, or past Window since the schedule
	// first fell due, ends in publish_failed (1, 2, 4, 8 minutes; 15 minutes).
	Backoff []time.Duration
	Window  time.Duration
	// ReviewWindow is how long after review_due_at the scan still announces it (2 days); ReviewPage the articles read per page (500).
	ReviewWindow time.Duration
	ReviewPage   int
	// Claim lists the due schedules (nil: the system claim function, on the system pool). A test seam.
	Claim func(ctx context.Context, limit int) ([]DueRef, error)
	// Placement is the tenancy placement of the system and tenant transactions (nil in single_db mode).
	Placement *tenancy.Placement
	// AfterArticle is called after each article of a run was settled (a test seam; an error ends the run).
	AfterArticle func(n int) error
}

// Register adds both handlers to a registry (lane A registers them at start-up).
func (j DueJobs) Register(r jobs.Registry) {
	r.Register(PublishDueKind, j.PublishDue)
	r.Register(ReviewDueKind, j.ReviewDue)
}

func (j DueJobs) batch() int      { return orDefault(j.Batch, 50) }
func (j DueJobs) maxBatches() int { return orDefault(j.MaxBatches, 4) }

func (j DueJobs) backoff() []time.Duration {
	if len(j.Backoff) > 0 {
		return j.Backoff
	}
	return []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute}
}

func (j DueJobs) window() time.Duration {
	if j.Window > 0 {
		return j.Window
	}
	return 15 * time.Minute
}

func orDefault(v, d int) int {
	if v > 0 {
		return v
	}
	return d
}

// beat renews the queue claim (Progress extends the lease; a lost claim cancels the context of the handler).
func beat(run jobs.Run, done int) {
	if run.Progress != nil {
		run.Progress(done, 0)
	} else if run.Heartbeat != nil {
		run.Heartbeat()
	}
}

func (j DueJobs) claim(ctx context.Context, limit int) (refs []DueRef, err error) {
	if j.Claim != nil {
		return j.Claim(ctx, limit)
	}
	err = j.Svc.db.WithTx(ctx, db.SystemTx(j.Placement), func(ctx context.Context, tx db.Tx) (err error) {
		refs, err = j.Svc.store.Claim(ctx, tx, limit)
		return err
	})
	return refs, err
}
