package fieldcfg

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// PgJobs enqueues fields.recompute in the publish transaction (a rollback leaves no job). One pending job per workspace.
type PgJobs struct{}

func (PgJobs) EnqueueRecompute(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
	_, err := jobs.Enqueue(ctx, tx, jobs.Job{Kind: RecomputeKind, Payload: RecomputePayload{}.Marshal(), GroupKey: "fields:" + ws.String(), DedupeKey: "fields.recompute:" + ws.String()})
	return err
}
