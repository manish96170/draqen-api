package main

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// run starts the worker of one role. Inside Lambda it serves SQS events through the U15 adapter; elsewhere it subscribes to every queue of
// the role (and, for the events role, runs the outbox relay) until ctx ends (SIGTERM). Both end with the closing flush.
func run(ctx context.Context, plan *boot.Plan, r role, getenv func(string) string, hc *http.Client) int {
	out, api := plan.Options.Out, getenv("AWS_LAMBDA_RUNTIME_API")
	app, hs, err := build(ctx, plan, r, api != "")
	if err != nil {
		boot.Report(out, "worker: start failed", err)
		if api != "" {
			_ = boot.InitError(ctx, api, hc, err)
		}
		return 1
	}
	if api != "" {
		err = serveLambda(ctx, plan, api, hc, hs)
	} else {
		err = consume(ctx, app, r, hs)
	}
	code := 0
	if err != nil {
		boot.Report(out, "worker: stopped with an error", err)
		code = 1
	}
	if err := boot.Flush(ctx, app); err != nil {
		boot.Report(out, "worker: flush failed", err)
	}
	return code
}

func serveLambda(ctx context.Context, plan *boot.Plan, api string, hc *http.Client, hs map[string]queue.Handler) error {
	h, err := lambdaHandler(hs, plan.Settings.Stage, plan.OnDead)
	if err != nil {
		return err
	}
	return boot.RunLambda(ctx, api, hc, boot.Typed(h))
}

// consume runs one Subscribe per queue; the first failure stops the others.
func consume(ctx context.Context, app *bootstrap.App, r role, hs map[string]queue.Handler) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error
	spawn := func(f func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := f(); err != nil && ctx.Err() == nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
				cancel()
			}
		}()
	}
	for _, q := range r.queues() {
		spawn(func() error { return app.Queue.Subscribe(ctx, q, hs[q], queue.SubOpts{}) })
	}
	if r == roleEvents {
		spawn(func() error { return app.Events.Run(ctx) })
	}
	wg.Wait()
	return errors.Join(errs...)
}
