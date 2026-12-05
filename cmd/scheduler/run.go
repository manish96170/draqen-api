package main

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/adapters"
)

// run serves EventBridge Scheduler events when it runs inside Lambda (each event names a tick and its due slot), and otherwise runs the
// container ticker until ctx ends (SIGTERM). Both end with the closing flush.
func run(ctx context.Context, plan *boot.Plan, getenv func(string) string, hc *http.Client) int {
	out := plan.Options.Out
	app, s, err := build(ctx, plan)
	if err != nil {
		boot.Report(out, "scheduler: start failed", err)
		if api := getenv("AWS_LAMBDA_RUNTIME_API"); api != "" {
			_ = boot.InitError(ctx, api, hc, err)
		}
		return 1
	}
	code := 0
	if api := getenv("AWS_LAMBDA_RUNTIME_API"); api != "" {
		err = boot.RunLambda(ctx, api, hc, boot.TypedErr(adapters.TickHandler(s)))
	} else {
		err = s.Run(ctx)
	}
	if err != nil {
		boot.Report(out, "scheduler: stopped with an error", err)
		code = 1
	}
	if err := boot.Flush(ctx, app); err != nil {
		boot.Report(out, "scheduler: flush failed", err)
	}
	return code
}
