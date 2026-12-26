// kb:authoring

package article

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// PublishDue publishes the articles whose scheduled time has come. The claim (planning.claim_due_kb_publications) takes no lock and has no
// backoff, so it only names candidates: each article is then settled in its own transaction on the locked row (fire). One article that keeps
// failing is pushed back (publish_attempts) or ended (publish_failed) and is also left out of the rest of the run, so it cannot starve the
// others. The claim is renewed and ctx checked before every article; a rerun is harmless (a published article has no schedule left).
func (j DueJobs) PublishDue(ctx context.Context, run jobs.Run) error {
	if j.Svc == nil {
		return ErrBadDeps
	}
	seen := map[uuid.UUID]bool{}
	done := 0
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
				return err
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
			return nil
		}
	}
	return nil
}
