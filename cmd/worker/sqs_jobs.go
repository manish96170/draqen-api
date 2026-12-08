package main

import (
	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// ErrJobsSQSOff: in SQS mode a job message is a pointer, and without the pointer runner the handler would run on the pointer as if it were the payload.
// The jobs worker therefore refuses to start in Lambda with QUEUE_MODE=sqs unless JOBS_SQS_POINTER=true (fail closed).
var ErrJobsSQSOff error = &boot.SafeError{Class: "config", Msg: "worker: the jobs role in SQS mode needs the pointer runner: set JOBS_SQS_POINTER=true " +
	"(the migration 20260101000758_jobs_claim_by_id must be applied)"}

// jobHandler is the handler of every jobs queue; sqs is true in Lambda with QUEUE_MODE=sqs. Any other worker keeps the Postgres claim: the Queue subscribes and run.Handle
// is its handler. In Lambda with QUEUE_MODE=sqs the delivery is the SQS pointer, resolved by the claim-by-id function of a Postgres adapter on the
// worker's own pools; the SQS adapter of the app is not used for it, and nothing is claimed unless the switch is on.
func jobHandler(app *bootstrap.App, plan *boot.Plan, run *jobs.Runner, sqs bool) (queue.Handler, error) {
	if !sqs {
		return run.Handle, nil
	}
	if !plan.JobsSQS.Enabled {
		return nil, ErrJobsSQSOff
	}
	pg := queue.NewPostgresWith(app.DB, app.Clock, queue.PGOpts{}, queue.PGConfig{WorkerID: "sqs", Metrics: app.Obs})
	return jobs.NewPointerRunner(pg, run), nil
}
