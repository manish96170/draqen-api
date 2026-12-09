package main

import (
	"context"
	"time"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/partitions/gate"
	"github.com/manish96170/draqen-api/internal/platform/scheduler"
)

// outboxAge is the age a row must reach before tick-outbox relays it (events.md section 6).
const outboxAge = 5 * time.Second

// ErrNoObjectStore: the audit anchor needs an object store with object_lock and conditional_put. Set OBJECT_STORE=s3 with S3_BUCKET_AUDIT and
// S3_LOCK_BUCKETS=audit (main opens and probes it), or inject Options.Objects. Without one the scheduler does not start (fail closed).
var ErrNoObjectStore error = &boot.SafeError{Class: "config", Msg: "scheduler: the audit anchor needs an object store with object_lock and conditional_put; " +
	"configure OBJECT_STORE=s3 (with S3_BUCKET_AUDIT and S3_LOCK_BUCKETS=audit) or inject Options.Objects; the scheduler does not start without it"}

// build assembles the App and one Scheduler with the platform ticks (tick-outbox, tick-jobs, tick-partitions) and the audit chain ticks. The scheduler is
// never built without the audit ticks (a gate test of the audit package pins it).
func build(ctx context.Context, plan *boot.Plan) (*bootstrap.App, *scheduler.Scheduler, error) {
	if plan.Options.Objects == nil {
		return nil, nil, ErrNoObjectStore
	}
	app, err := plan.Build(ctx)
	if err != nil {
		return nil, nil, err
	}
	s, err := newScheduler(app, plan)
	if err != nil {
		_ = boot.Flush(ctx, app)
		return nil, nil, err
	}
	return app, s, nil
}

func newScheduler(app *bootstrap.App, plan *boot.Plan) (*scheduler.Scheduler, error) {
	platform, err := scheduler.Platform(scheduler.PlatformDeps{Jobs: boot.TickJobsDispatcher(app, plan), Reap: boot.TickReapFunc(app, plan), Outbox: func(ctx context.Context) error {
		_, err := app.Events.Sweep(ctx, outboxAge)
		return err
	}, Partitions: gate.GateTick(app.DB, app.Clock, gate.Alerts{Default: gate.OutboxAlert(app.DB, app.Clock)})})
	if err != nil {
		return nil, err
	}
	cfg := audit.Config{Clock: app.Clock}
	sealer, err := audit.NewSealer(app.DB, cfg)
	if err != nil {
		return nil, err
	}
	anchorer, err := audit.NewAnchorer(app.DB, audit.AnchorConfig{Config: cfg, Store: plan.Options.Objects, Retention: audit.MinRetention})
	if err != nil {
		return nil, err
	}
	chain, err := audit.Ticks(sealer, anchorer)
	if err != nil {
		return nil, err
	}
	return scheduler.New(app.DB, append(platform, chain...)...)
}
