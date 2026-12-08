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
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func main() {
	ctx, stop := boot.SignalContext(context.Background())
	hc := &http.Client{}
	plan, code := prepare(ctx, boot.OS(), hc)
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

// prepare reads the configuration and opens the S3 object store (OBJECT_STORE=s3) before events.Configure, which carries the store. A failure is
// reported, and posted to /init/error when the process runs in Lambda, before the exit code is returned with a nil plan.
func prepare(ctx context.Context, in boot.Inputs, hc *http.Client) (*boot.Plan, int) {
	plan, code := boot.StartPlan(ctx, in, db.ProfileScheduler, "scheduler", hc)
	if plan == nil {
		return nil, code
	}
	// the audit anchor needs the audit bucket with Object Lock; the bucket of spilled payloads is optional
	if err := plan.OpenObjects(ctx, []objectstore.Bucket{objectstore.Audit}, []objectstore.Bucket{objectstore.Audit}); err != nil {
		return nil, boot.FailStart(ctx, in, hc, "scheduler: object store failed", err)
	}
	return plan, 0
}

// runEnv is the getenv the binary hands to run: the process environment without the owner DSN and the libpq credentials.
func runEnv(p *boot.Plan) func(string) string { return boot.RuntimeGetenv(os.Getenv, p.Profile) }
