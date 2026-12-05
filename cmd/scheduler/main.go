// Command scheduler: EventBridge Scheduler target and container ticker.
// Owner feature: F00. F00-U24.
package main

import (
	"context"
	"net/http"
	"os"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

func main() {
	in := boot.OS()
	plan, err := boot.NewPlan(in, db.ProfileScheduler)
	if err != nil {
		boot.Report(in.Out, "scheduler: invalid configuration", err)
		os.Exit(2)
	}
	// Process-wide state: only a main may write it (tenantctxlint).
	events.Configure(plan.EventsDeps())
	obs.Configure(plan.ObsConfig())

	ctx, stop := boot.SignalContext(context.Background())
	code := run(ctx, plan, os.Getenv, &http.Client{})
	stop()
	os.Exit(code)
}
