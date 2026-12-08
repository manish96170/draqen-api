// Command worker: queue consumer; --role=events|jobs.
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
	plan, r, code := prepare(ctx, os.Args[1:], boot.OS(), hc)
	if plan == nil {
		stop()
		os.Exit(code)
	}
	// Process-wide state: only a main may write it (tenantctxlint).
	events.Configure(plan.EventsDeps())
	obs.Configure(plan.ObsConfig())

	code = run(ctx, plan, r, runEnv(plan), hc)
	stop()
	os.Exit(code)
}

// prepare reads the role and the configuration. A failure of either is reported, and posted to /init/error when the process runs in
// Lambda, before the exit code is returned with a nil plan.
func prepare(ctx context.Context, args []string, in boot.Inputs, hc *http.Client) (*boot.Plan, role, int) {
	getenv := func(k string) string {
		v, _ := in.Lookup(k)
		return v
	}
	r, err := parseRole(args, getenv)
	if err != nil {
		return nil, "", boot.FailStart(ctx, in, hc, "worker: invalid role", err)
	}
	plan, code := boot.StartPlan(ctx, in, db.ProfileWorker, "worker", hc)
	return plan, r, code
}

// runEnv is the getenv the binary hands to run: the process environment without the owner DSN and the libpq credentials.
func runEnv(p *boot.Plan) func(string) string { return boot.RuntimeGetenv(os.Getenv, p.Profile) }
