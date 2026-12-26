// kb:authoring

package article

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// PublishDue publishes the articles whose scheduled time has come. The claim (planning.claim_due_kb_publications) takes no lock and has no
// backoff, so it only names candidates: each article is then settled in its own transaction on the locked row (fire). One article that keeps
// failing is pushed back (publish_attempts) or ended (publish_failed) and is also left out of the rest of the run, so it cannot starve the
// others (a failure that even the minimal parking write cannot record is logged, counted and the run goes on; only ctx ends it early). A cap:
// 4 batches of 50 = 200 articles per tick; the guard lock serializes the publishes of a workspace, so a burst beyond that waits for the next ticks
// (oldest first, a minute each). The claim is renewed and ctx checked before every article; a rerun is harmless (a published article has no schedule left).
func (j DueJobs) PublishDue(ctx context.Context, run jobs.Run) error {
	if j.Svc == nil {
		return ErrBadDeps
	}
	seen := map[uuid.UUID]bool{}
	done, failed := 0, 0
	for b := 0; b < j.maxBatches(); b++ {
		limit := j.batch() + len(seen)
		if limit > 1000 {
			limit = 1000
		}
		refs, err := j.claim(ctx, limit)
		if err != nil {
			return err
		}
		fresh := 0
		for _, ref := range refs {
			if seen[ref.ID] {
				continue
			}
			seen[ref.ID], fresh = true, fresh+1
			if err = ctx.Err(); err != nil {
				return err
			}
			if err = j.Svc.fireOne(ctx, j.Placement, ref, j.backoff(), j.window()); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				// the article could not even be parked: it stays seen (not tried again in this run) and the others go on. Next tick it is the oldest
				// candidate again, which is bounded: its settle and park writes are retried once per tick and a database that refuses both
				// refuses every article, so nothing else would have run either.
				slog.Error("kb: scheduled publish left unsettled", "workspace_id", ref.WS, "article_id", ref.ID, "job_kind", PublishDueKind, "error", err.Error())
				failed++
				continue
			}
			done++
			beat(run, done)
			if j.AfterArticle != nil {
				if err = j.AfterArticle(done); err != nil {
					return err
				}
			}
		}
		if fresh == 0 || len(refs) < limit {
			return j.unsettled(failed)
		}
	}
	return j.unsettled(failed)
}

// unsettled ends a run: articles that stayed unsettled make the run fail (so the queue retries and alerts) after every other article was served.
func (j DueJobs) unsettled(n int) error {
	if n > 0 {
		return fmt.Errorf("kb: %d scheduled publications left unsettled", n)
	}
	return nil
}
