package main

import (
	"context"
	"fmt"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/events/eventqueue"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// ErrNoDeadRecorder: in Lambda the SQS redrive to the DLQ must be recorded as system.dlq_message_received. The recorder is adapters.DeadRecorder over
// a tenancy.WorkspaceResolver; no real resolver exists until the identity module lands, so a worker without one does not start (fail closed).
var ErrNoDeadRecorder error = &boot.SafeError{Class: "config", Msg: "worker: an SQS worker needs a DLQ recorder (system.dlq_message_received): inject boot.Inputs.Workspaces " +
	"(a tenancy.WorkspaceResolver; none exists yet, open item) or boot.Inputs.OnDead"}

// build assembles the App and the handler of every queue of the role. The consumer registry and the job registry are sealed here, after
// the modules registered in Build; a module registers a job handler on App.Jobs and an events consumer with App.RegisterConsumer. A
// delivery on a queue with no consumer is a permanent failure, never a silent ack. The events role also returns its Events (dispatcher and, when
// enabled, the catch-up loop); the jobs role returns nil.
func build(ctx context.Context, plan *boot.Plan, r role, lambda bool) (*bootstrap.App, map[string]queue.Handler, *boot.Events, error) {
	sqs := lambda && plan.Settings.Queue == bootstrap.QueueSQS
	if sqs && !plan.HasDeadRecorder() {
		return nil, nil, nil, ErrNoDeadRecorder
	}
	app, err := plan.Build(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	if sqs {
		if plan.OnDead, err = plan.DeadRecorderFor(app); err != nil {
			_ = boot.Flush(ctx, app)
			return nil, nil, nil, err
		}
	}
	h, ev, err := handlers(app, plan, r, sqs)
	if err != nil {
		_ = boot.Flush(ctx, app)
		return nil, nil, nil, err
	}
	return app, h, ev, nil
}

func handlers(app *bootstrap.App, plan *boot.Plan, r role, sqs bool) (map[string]queue.Handler, *boot.Events, error) {
	out := map[string]queue.Handler{}
	if r == roleJobs {
		reg, ok := app.Jobs.(*jobs.Reg)
		if !ok {
			return nil, nil, fmt.Errorf("worker: the job registry is %T, not *jobs.Reg, and cannot be sealed", app.Jobs)
		}
		reg.Seal()
		run := &jobs.Runner{Reg: reg, DB: app.DB, Clock: app.Clock}
		h, err := jobHandler(app, plan, run, sqs)
		if err != nil {
			return nil, nil, err
		}
		for _, q := range r.queues() {
			out[q] = h
		}
		return out, nil, nil
	}
	ev, err := boot.EventsWiring(app, plan)
	if err != nil {
		return nil, nil, err
	}
	for _, q := range r.queues() {
		out[q] = eventqueue.Handler(ev.Dispatcher, q)
	}
	return out, ev, nil
}
