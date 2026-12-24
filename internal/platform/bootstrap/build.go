package bootstrap

import (
	"context"
	"errors"
	"os"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Build assembles the App for profile p from the process env (Load), with no extra ports: see BuildWith for what that leaves unwired.
func Build(ctx context.Context, p Profile, mods ...Module) (*App, error) {
	return BuildWith(ctx, Options{}, p, mods...)
}

// BuildWith parses env table 8.12 for p, resolves SSM references once, opens only the pools the profile permits (db.Open dials nothing),
// wires the platform services and runs Register of every module. Every problem found before a service is built (variables, ports) is
// returned together; module failures are returned together and each names its module. On error everything built so far is closed.
func BuildWith(ctx context.Context, o Options, p Profile, mods ...Module) (*App, error) {
	if o.Lookup == nil {
		o.Lookup = os.LookupEnv
	}
	if o.Clock == nil {
		o.Clock = clock.System()
	}
	st, err := LoadFrom(o.Lookup, p)
	if err != nil {
		return nil, err
	}
	pools, err := PoolsFor(p)
	if err != nil {
		return nil, err
	}
	if miss := o.missing(st, pools); len(miss) > 0 {
		return nil, &MissingPortsError{Profile: p, Ports: miss}
	}
	if o.Secrets == nil {
		o.Secrets = defaultSecrets(o.SSM)
	}
	if err := ResolveDSNs(ctx, &st, o.Secrets); err != nil {
		return nil, err
	}
	if o.cursors, err = loadCursorRing(ctx, o, st); err != nil {
		return nil, err
	}
	app, err := assemble(ctx, o, st, pools, mods)
	if err != nil {
		if app != nil {
			_ = app.Close(ctx)
		}
		return nil, err
	}
	if err := Register(app, mods); err != nil {
		_ = app.Close(ctx)
		return nil, err
	}
	return app, nil
}

// Close stops what Build started, newest first: the usage buffer and limiter flush, then the pools. It is safe to call twice.
func (a *App) Close(ctx context.Context) error {
	var errs []error
	for i := len(a.closers) - 1; i >= 0; i-- {
		errs = append(errs, a.closers[i](ctx))
	}
	a.closers = nil
	return errors.Join(errs...)
}

// systemPool reports whether this process holds the draqen_system pool (required for worker and scheduler, optional in test).
func systemPool(st Settings, pools Pools) bool {
	return pools.System == required || st.DB.SystemDSN != "" || st.Refs["DB_SYSTEM_DSN"] != ""
}

func (o Options) missing(st Settings, pools Pools) (m []string) {
	if st.Profile == db.ProfileMigrate {
		return nil
	}
	need := func(ok bool, name string) {
		if !ok {
			m = append(m, name)
		}
	}
	need(o.Snapshots != nil, "Snapshots (authz.SnapshotLoader)")
	need(o.AuthzCatalog != nil, "AuthzCatalog (authz.Registry)")
	need(o.FlagsSource != nil || o.FlagsFor != nil, "FlagsSource (flags.Source)")
	need(o.Catalogue != nil, "Catalogue (events.Catalogue)")
	need(o.LimiterStore != nil || systemPool(st, pools), "LimiterStore (ratelimit.Store; the api profile has no system pool)")
	need(st.Queue != QueueSQS || st.QueuePrefix == "" || len(o.QueueNames) > 0 || len(st.QueueURLs) > 0,
		"QueueNames (QUEUE_URL_PREFIX only expands names the caller lists; no queue list exists in the repo)")
	need(st.Queue != QueueSQS || o.SQS != nil, "SQS (queue.SQSAPI, QUEUE_MODE=sqs)")
	need(!systemPool(st, pools) || st.Queue != QueueSQS || o.RelayPublisher != nil, "RelayPublisher (events.ModePublisher; the SQS queue has no fenced publish)")
	return m
}
