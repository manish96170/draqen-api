// Command server: net/http adapter (containers, Cloud Run, on-prem, dq dev).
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
	in := boot.OS()
	if code := bootMigrate(ctx, in, nil); code != 0 {
		stop()
		os.Exit(code)
	}
	plan, code := boot.StartPlan(ctx, in, db.ProfileAPI, "server", &http.Client{})
	if plan == nil {
		stop()
		os.Exit(code)
	}
	// Process-wide state: only a main may write it (tenantctxlint).
	events.Configure(plan.EventsDeps())
	obs.Configure(plan.ObsConfig())

	code = run(ctx, plan, runEnv(plan))
	stop()
	os.Exit(code)
}

// runEnv is the getenv the binary hands to run: the process environment without the owner DSN and the libpq credentials.
func runEnv(p *boot.Plan) func(string) string { return boot.RuntimeGetenv(os.Getenv, p.Profile) }
