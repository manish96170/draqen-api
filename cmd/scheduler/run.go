package main

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/adapters"
)

// run serves EventBridge Scheduler events when it runs inside Lambda (each event lists the ticks of a schedule and their due slot), and otherwise runs the
// container ticker until ctx ends (SIGTERM). Both end with the closing flush.
func run(ctx context.Context, plan *boot.Plan, getenv func(string) string, hc *http.Client) int {
	out := plan.Options.Out
	rt := boot.Runtime{API: getenv("AWS_LAMBDA_RUNTIME_API"), Client: hc, Out: out}
	app, s, err := build(ctx, plan)
	if err != nil {
		rt.InitError(ctx, "scheduler: start failed", err)
		return 1
	}
	code := 0
	if rt.API != "" {
		rt.Flush = boot.InvocationFlush(app, out)
		err = boot.RunLambda(ctx, rt, boot.Typed(adapters.TickHandler(s)))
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
