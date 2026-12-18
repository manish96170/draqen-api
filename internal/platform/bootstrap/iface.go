package bootstrap

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/flags"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/settings"
	"github.com/manish96170/draqen-api/internal/platform/usage"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// Profile is one of db.ProfileAPI, ProfileWorker, ProfileScheduler, ProfileMigrate, ProfileTest.
type Profile = db.Profile

// App is built by name only (keyed literals). Files (the files.Presigner port returning objectstore.Upload, portability R5) is deferred to
// F05-U05, which adds the field with the real type; no placeholder type is frozen here.
type App struct {
	DB           db.DB
	Authz        authz.Authorizer
	Visibility   visibility.Composer
	Events       events.Relay
	Consumers    *events.ConsumerRegistry // modules register on it in Register; the worker seals it (RegisterConsumer)
	Queue        queue.Queue
	Jobs         jobs.Registry
	Settings     settings.Service
	Config       config.Engine
	Entitlements entitlements.Service
	Usage        usage.Meter
	Flags        flags.Service
	Limiter      ratelimit.Limiter
	Idem         idempotency.Store
	Router       router.Registry
	Clock        clock.Clock
	Obs          obs.Metrics
	Cursors      *cursorkey.Ring // server key of sealed list cursors; nil when CURSOR_KEY_REF is unset (see Options.RequireCursorKey), then DeriveKey errors

	closers []func(context.Context) error // run newest first by Close
}

// Module is implemented by each internal/<module>/module.go: routes, consumers, jobs, ticks, layer providers, settings registry.
type Module interface {
	Name() string
	Register(app *App) error
}
