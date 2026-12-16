package publish

import (
	"context"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// JobRecompute enqueues issues.recompute_status_category in the publish transaction (RULE-4, F06 8.4 step 6): a rollback leaves no job. The job does
// not touch started_at or completed_at of existing issues (RULE-4).
type JobRecompute struct{}

var _ Recompute = JobRecompute{}

func (JobRecompute) EnqueueRecompute(ctx context.Context, tx db.Tx, wf uuid.UUID, statusIDs []uuid.UUID) error {
	keys := make([]string, 0, len(statusIDs))
	for _, id := range statusIDs {
		keys = append(keys, id.String())
	}
	sort.Strings(keys)
	payload := map[string]any{"workflow_id": wf, "status_ids": statusIDs}
	_, err := jobs.Enqueue(ctx, tx, jobs.Job{Kind: RecomputeKind, Payload: payload, GroupKey: "wf:" + wf.String(), DedupeKey: wf.String() + ":" + strings.Join(keys, ",")})
	return err
}
