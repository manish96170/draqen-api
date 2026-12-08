package boot

import (
	"context"
	"encoding/json"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/scheduler"
)

// JobsRepublisher is the scheduler.Dispatcher of tick-jobs: it publishes a queued, undispatched jobs row to its SQS queue. The system role
// never reads the payload, so the message carries a pointer ({"v":1,"job_id":...}) and the job id is the dedupe key (a FIFO queue drops a
// repeat within five minutes; the runner stays idempotent for the rest, the publish being at least once). A job without a group key is its
// own group, so it is never serialised behind another.
func JobsRepublisher(q queue.Queue) scheduler.Dispatcher {
	return func(ctx context.Context, j scheduler.PendingJob) error {
		id := j.ID.String()
		body, err := json.Marshal(map[string]any{"v": 1, "job_id": id})
		if err != nil {
			return err
		}
		g := j.GroupKey
		if g == "" {
			g = id
		}
		return q.Publish(ctx, queue.Message{Queue: j.Queue, Kind: j.Kind, WorkspaceID: j.Workspace, Payload: body, GroupKey: g, DedupeKey: id})
	}
}

// TickJobsDispatcher is the dispatcher to put in scheduler.PlatformDeps.Jobs: set in SQS mode, nil in container mode, where the jobs table is
// the queue itself and there is nothing to republish.
func TickJobsDispatcher(app *bootstrap.App, plan *Plan) scheduler.Dispatcher {
	if plan.Settings.Queue != bootstrap.QueueSQS {
		return nil
	}
	return JobsRepublisher(app.Queue)
}

// TickReapFunc is PlatformDeps.Reap: in SQS mode the scheduler re-queues the claims whose lease expired (the container worker's Subscribe loop does it
// elsewhere), so a crashed worker's job is republished by tick-jobs. Nil in container mode.
func TickReapFunc(app *bootstrap.App, plan *Plan) func(ctx context.Context) error {
	if plan.Settings.Queue != bootstrap.QueueSQS {
		return nil
	}
	pg := queue.NewPostgresWith(app.DB, app.Clock, queue.PGOpts{}, queue.PGConfig{Metrics: app.Obs})
	return func(ctx context.Context) error { _, err := pg.Reap(ctx); return err }
}
