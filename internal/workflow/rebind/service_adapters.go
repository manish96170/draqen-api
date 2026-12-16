package rebind

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// PgEmitter is the Emitter over the events unit of the transaction.
type PgEmitter struct{}

func (PgEmitter) Emit(ctx context.Context, tx db.Tx, ev events.Event) error {
	return events.From(tx).Emit(ctx, ev)
}

// PgBumper is the Bumper over config.Bump.
type PgBumper struct{}

func (PgBumper) Bump(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
	return config.Bump(ctx, tx, ws, "workflow")
}

// PgEnqueuer is the Enqueuer over the platform jobs table. One active job per (team, type): a repeated request returns the running job.
type PgEnqueuer struct{}

func (PgEnqueuer) Enqueue(ctx context.Context, tx db.Tx, p Payload) (uuid.UUID, error) {
	return jobs.EnqueueKind(ctx, tx, Kind, p, jobs.JobOpts{DedupeKey: DedupeKey(p.TeamID, p.IssueTypeID)})
}

// DedupeKey is the job idempotency key of a (team, issue type): one active rebind per binding. The key also answers "is a rebind running".
func DedupeKey(team, typ uuid.UUID) string { return "wf-rebind:" + team.String() + ":" + typ.String() }
