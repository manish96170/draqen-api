package main

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/adapters"
)

// run builds the App once per cold start (no database connection is dialled: the pools open lazily), then serves invocations from the
// Runtime API until ctx ends. A start failure is reported to the Runtime API as an init error, so the platform records it instead of a
// timeout. Each invocation flushes usage and limiter deltas before it returns (RULE-31).
func run(ctx context.Context, plan *boot.Plan, getenv func(string) string, hc *http.Client) int {
	out := plan.Options.Out
	rt := boot.Runtime{API: getenv("AWS_LAMBDA_RUNTIME_API"), Client: hc, Out: out}
	if rt.API == "" {
		boot.Report(out, "lambda: not running inside Lambda", &boot.SafeError{Class: "environment", Msg: "AWS_LAMBDA_RUNTIME_API is not set; use cmd/server for a container"})
		return 2
	}
	app, err := plan.Build(ctx)
	if err != nil {
		rt.InitError(ctx, "lambda: start failed", err)
		return 1
	}
	mux := http.NewServeMux()
	app.Router.Mount(mux)
	rt.Flush = boot.InvocationFlush(app, out)
	code := 0
	if err := boot.RunLambda(ctx, rt, boot.Typed(adapters.APIGWHandler(mux, adapters.APIGWOptions{}))); err != nil {
		boot.Report(out, "lambda: runtime loop failed", err)
		code = 1
	}
	if err := boot.Flush(ctx, app); err != nil {
		boot.Report(out, "lambda: flush failed", err)
	}
	return code
}
