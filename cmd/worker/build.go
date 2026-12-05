package main

import (
	"context"
	"fmt"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/events/eventqueue"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// ErrNoDeadRecorder: in Lambda the SQS redrive to the DLQ must be recorded as system.dlq_message_received, and no recorder for SQS exists yet.
var ErrNoDeadRecorder error = &boot.SafeError{Class: "open-item", Msg: "worker: an SQS worker needs a DLQ recorder (system.dlq_message_received) and none exists yet (open item); inject boot.Inputs.OnDead"}

// build assembles the App and the handler of every queue of the role. The consumer registry and the job registry are sealed here, after
// the modules registered in Build; a module registers a job handler on App.Jobs. No module registers an events consumer yet (the App has
// no consumer registry), so an event queue delivers nothing until one does (open item): such a delivery is a permanent failure, never a
// silent ack.
func build(ctx context.Context, plan *boot.Plan, r role, lambda bool) (*bootstrap.App, map[string]queue.Handler, error) {
	if lambda && plan.Settings.Queue == bootstrap.QueueSQS && plan.OnDead == nil {
		return nil, nil, ErrNoDeadRecorder
	}
	app, err := plan.Build(ctx)
	if err != nil {
		return nil, nil, err
	}
	h, err := handlers(app, r)
	if err != nil {
		_ = boot.Flush(ctx, app)
		return nil, nil, err
	}
	return app, h, nil
}

func handlers(app *bootstrap.App, r role) (map[string]queue.Handler, error) {
	out := map[string]queue.Handler{}
	if r == roleJobs {
		reg, ok := app.Jobs.(*jobs.Reg)
		if !ok {
			return nil, fmt.Errorf("worker: the job registry is %T, not *jobs.Reg, and cannot be sealed", app.Jobs)
		}
		reg.Seal()
		run := &jobs.Runner{Reg: reg, DB: app.DB, Clock: app.Clock}
		for _, q := range r.queues() {
			out[q] = run.Handle
		}
		return out, nil
	}
	consumers := events.NewConsumerRegistry()
	consumers.Seal()
	d, err := events.NewDispatcher(events.DispatcherConfig{DB: app.DB, Metrics: app.Obs, Registry: consumers})
	if err != nil {
		return nil, err
	}
	for _, q := range r.queues() {
		out[q] = eventqueue.Handler(d, q)
	}
	return out, nil
}
