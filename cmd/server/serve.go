package main

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/adapters"
)

const defaultAddr = ":8080"

// listenAddr is HTTP_ADDR, else :PORT (Cloud Run), else :8080.
func listenAddr(getenv func(string) string) string {
	if a := getenv("HTTP_ADDR"); a != "" {
		return a
	}
	if p := getenv("PORT"); p != "" {
		return ":" + p
	}
	return defaultAddr
}

// run builds the App, listens and serves until ctx ends (SIGTERM), then drains for adapters.ShutdownTimeout and flushes usage, limiter and
// pools. It returns the process exit code. Nothing is dialled before the first request: the pools open lazily.
func run(ctx context.Context, plan *boot.Plan, getenv func(string) string) int {
	ln, err := net.Listen("tcp", listenAddr(getenv))
	if err != nil {
		boot.Report(plan.Options.Out, "server: listen failed", err)
		return 1
	}
	return serve(ctx, plan, ln, getenv)
}

func serve(ctx context.Context, plan *boot.Plan, ln net.Listener, getenv func(string) string) int {
	app, err := plan.Build(ctx)
	if err != nil {
		_ = ln.Close()
		boot.Report(plan.Options.Out, "server: start failed", err)
		return 1
	}
	mux := http.NewServeMux()
	app.Router.Mount(mux)
	opts := adapters.HTTPOptions{Flush: func(ctx context.Context) {
		if err := app.Close(ctx); err != nil {
			boot.Report(plan.Options.Out, "server: flush failed", err)
		}
	}}
	if getenv("PPROF") == "true" {
		opts.PprofAddr = "127.0.0.1:6060"
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	if err := adapters.Serve(ctx, srv, ln, opts); err != nil {
		boot.Report(plan.Options.Out, "server: stopped with an error", err)
		return 1
	}
	return 0
}
