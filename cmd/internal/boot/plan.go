package boot

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
	"github.com/manish96170/draqen-api/internal/platform/transports"
)

// ErrRelayPublisher: a worker or scheduler in QUEUE_MODE=sqs has no publisher for the outbox relay. The SQS queue has no fenced publish
// (open item B46-1, owner decision on the fence design) and the Postgres transaction publisher is not valid for a network queue, so the
// binary refuses to start instead of relaying with a fence it invented.
var ErrRelayPublisher error = &SafeError{Class: "open-item", Msg: "boot: QUEUE_MODE=sqs needs an events.ModePublisher for the outbox relay, and the SQS queue has no fenced publish yet " +
	"(open item B46-1, awaiting the owner); use QUEUE_MODE=postgres, or inject Options.RelayPublisher"}

// DeadRecorder records system.dlq_message_received for a delivery that will not be handled again (idempotent per Delivery.ID).
type DeadRecorder func(ctx context.Context, d queue.Delivery, cause error) error

// Plan is what a binary knows before it opens a database: the parsed settings, the Options with the generated catalogues filled in, and
// the SSM cache. The cache is created here, once per cold start, and kept on the Plan, so a later Build reads each parameter once.
type Plan struct {
	Profile  bootstrap.Profile
	Settings bootstrap.Settings
	Options  bootstrap.Options
	SSM      *bootstrap.SSMCache // nil when the process has no SSM client
	OnDead   DeadRecorder        // records a message that SQS will redrive to the DLQ; set by a test, else built by DeadRecorderFor
	// Workspaces is the tenancy.WorkspaceResolver of the DLQ recorder (the extension point of B52-4); nil means no recorder can be built.
	Workspaces tenancy.WorkspaceResolver
	CatchUp    CatchUpConfig // the explicit catch-up switch (EVENTS_CATCHUP), worker profile only
	JobsSQS    JobsSQSConfig // SQS job delivery through the claim-by-id runner (JOBS_SQS_POINTER, F00-U120), Lambda worker only; off by default
	Objects    *ObjectConfig // the S3 store (OBJECT_STORE=s3); nil when off
	s3         S3Opener
	mods       []bootstrap.Module
}

// NewPlan parses the environment for profile p (every missing or malformed variable is reported together) and prepares Options. It dials
// nothing and reads no secret.
func NewPlan(in Inputs, p bootstrap.Profile) (*Plan, error) {
	o := in.Options
	if o.Lookup = in.Lookup; o.Lookup == nil {
		o.Lookup = os.LookupEnv
	}
	if o.Clock = in.Clock; o.Clock == nil {
		o.Clock = clock.System()
	}
	o.Out = in.Out
	if len(o.QueueNames) == 0 {
		o.QueueNames = QueueNames()
	}
	if p != db.ProfileMigrate {
		environ := in.Environ
		if environ == nil {
			environ = os.Environ
		}
		if err := db.CheckPGEnv(environ()); err != nil {
			return nil, &SafeError{Class: "config", Msg: err.Error(), Cause: err}
		}
	}
	raw := o.Lookup
	o.Lookup = RuntimeLookup(raw, p)
	pl := &Plan{Profile: p, OnDead: in.OnDead, Workspaces: in.Workspaces, s3: in.S3}
	if in.SSM != nil {
		pl.SSM = bootstrap.NewSSMCache(in.SSM)
		o.SSM = pl.SSM
	}
	pl.Options = platform.Wire(o)
	st, err := bootstrap.LoadFrom(raw, p) // the raw view: a stray owner DSN fails start-up
	if err != nil {
		return nil, err
	}
	pl.Settings = st
	if err := pl.configure(raw); err != nil {
		return nil, err
	}
	get := func(k string) string { v, _ := raw(k); return strings.TrimSpace(v) }
	tc, err := transports.FromEnv(get)
	if err != nil {
		return nil, &SafeError{Class: "config", Msg: err.Error(), Cause: err}
	}
	if err := checkPlatformEnv(get("BUILT_AT"), get("MIN_UI_VERSION"), get("PUSH_URL"), get("COLLAB_URL")); err != nil {
		return nil, &SafeError{Class: "config", Msg: err.Error(), Cause: err}
	}
	tr := transports.Advertise(tc, transports.URLs{Push: get("PUSH_URL"), Collab: get("COLLAB_URL")})
	pl.mods = append([]bootstrap.Module{PlatformRoutes{Release: st.Release, GitSHA: st.GitSHA, Stage: st.Stage, BuiltAt: get("BUILT_AT"), MinUIVersion: get("MIN_UI_VERSION"), Transports: tr}}, append(platform.Modules(), in.Modules...)...)
	return pl, nil
}

// EventsDeps is the events.Deps of this process, for main to pass to events.Configure.
func (p *Plan) EventsDeps() events.Deps {
	return events.Deps{Catalogue: p.Options.Catalogue, Store: p.Options.Objects, Metrics: bootstrap.NewMetrics(p.Options, p.Settings)}
}

// ObsConfig is the obs.Config of this process, for main to pass to obs.Configure.
func (p *Plan) ObsConfig() obs.Config { return bootstrap.ObsConfig(p.Options, p.Settings) }

// Build assembles the App. It fails fast, before any pool is built, when a worker or scheduler would relay into SQS without a publisher, and
// it names every missing port (bootstrap reports them together) with the open items behind the ones this repository cannot yet supply.
func (p *Plan) Build(ctx context.Context) (*bootstrap.App, error) {
	if err := p.checkRelay(); err != nil {
		return nil, err
	}
	app, err := bootstrap.BuildWith(ctx, p.Options, p.Profile, p.mods...)
	if err != nil {
		return nil, explain(err)
	}
	return app, nil
}

func (p *Plan) checkRelay() error {
	system := p.Profile == db.ProfileWorker || p.Profile == db.ProfileScheduler
	if system && p.Settings.Queue == bootstrap.QueueSQS && p.Options.RelayPublisher == nil {
		return ErrRelayPublisher
	}
	return nil
}

// explain makes a Build failure safe to print. Only a *bootstrap.MissingPortsError (matched with errors.As, built from the fixed port names of
// bootstrap) keeps a message, and that message is rebuilt from its fields; any other failure, whatever its text, is described by its class.
func explain(err error) error {
	var mp *bootstrap.MissingPortsError
	if !errors.As(err, &mp) {
		return &SafeError{Class: "start", Msg: "start failed, details withheld; see the correlation id", Cause: err}
	}
	return &SafeError{Class: "missing-ports", Cause: err, Msg: "boot: missing ports for profile " + string(mp.Profile) + ": " + strings.Join(mp.Ports, ", ") +
		"; boot: open items (F00-U23 hand-offs, none approved): " +
		"no Postgres flags.Source and no authz.SnapshotLoader exist yet; " +
		"the api profile has no system pool, so ratelimit.PgStore cannot serve it and a LimiterStore must be injected; " +
		"the events catalogue needs a build with -tags eventcat; inject the ports through boot.Inputs.Options"}
}
