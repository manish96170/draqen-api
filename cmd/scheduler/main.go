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
	ctx, stop := boot.SignalContext(context.Background())
	hc := &http.Client{}
	plan, code := boot.StartPlan(ctx, boot.OS(), db.ProfileScheduler, "scheduler", hc)
	if plan == nil {
		stop()
		os.Exit(code)
	}
	// Process-wide state: only a main may write it (tenantctxlint).
	events.Configure(plan.EventsDeps())
	obs.Configure(plan.ObsConfig())

	code = run(ctx, plan, runEnv(plan), hc)
	stop()
	os.Exit(code)
}

// runEnv is the getenv the binary hands to run: the process environment without the owner DSN and the libpq credentials.
func runEnv(p *boot.Plan) func(string) string { return boot.RuntimeGetenv(os.Getenv, p.Profile) }
