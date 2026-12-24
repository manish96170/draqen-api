package bootstrap

import (
	"context"
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/flags"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/settings"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// assemble builds the App in dependency order; it stops at the first failure and returns the partly built App so the caller can Close it.
// The migrate profile gets the database (MigrateDSN only), the clock and observability, and no service that needs the application tables.
func assemble(ctx context.Context, o Options, st Settings, pools Pools, mods []Module) (*App, error) {
	a := &App{Clock: o.Clock, Cursors: o.cursors}
	core, met := newObs(o, st)
	a.Obs = met
	d, err := db.Open(ctx, st.DB, o.Clock)
	if err != nil {
		return a, errors.New("bootstrap: open database pools: " + err.Error())
	}
	a.DB = d
	a.closers = append(a.closers, func(context.Context) error { d.Close(); return nil })
	if st.Profile == db.ProfileMigrate {
		return a, nil
	}
	w := &wiring{o: o, st: st, a: a, core: core, hasSys: systemPool(st, pools), mods: mods}
	for _, step := range []func(context.Context) error{w.entitlements, w.settings, w.authz, w.queue, w.consumers, w.events, w.usage, w.flags, w.limiter, w.idem, w.router, w.config} {
		if err := step(ctx); err != nil {
			return a, err
		}
	}
	return a, nil
}

type wiring struct {
	o      Options
	st     Settings
	a      *App
	core   *obs.Core
	hasSys bool
	mods   []Module
	epochs *settings.LocalEpochs
}

func (w *wiring) entitlements(context.Context) (err error) {
	w.epochs = settings.NewLocalEpochs()
	src, err := entitlements.NewPgLoader(w.a.DB, w.a.Clock)
	if err != nil {
		return err
	}
	w.a.Entitlements, err = entitlements.New(entitlements.Deps{Source: src, Epochs: w.epochs, Clock: w.a.Clock, Metrics: w.a.Obs})
	return err
}

func (w *wiring) settings(context.Context) error {
	reg, err := settings.Load(w.o.SettingsFS...)
	if err != nil {
		return err
	}
	w.a.Settings, err = settings.New(settings.Deps{Registry: reg, Entitlements: w.a.Entitlements, Epoch: w.epochs.Epoch, Bump: w.epochs.Bump, Clock: w.a.Clock})
	return err
}

func (w *wiring) authz(context.Context) (err error) {
	w.a.Authz, err = authz.New(authz.Deps{Snapshots: w.o.Snapshots, Entitlements: w.a.Entitlements, Settings: w.a.Settings, Clock: w.a.Clock,
		Registry: w.o.AuthzCatalog, Auditor: authz.NewDBAuditor(w.a.DB)}), nil
	w.a.Visibility = visibility.NewComposerWith(w.a.Authz, visibility.Options{Clock: w.a.Clock, Snapshots: w.o.Snapshots}, w.o.Layers...)
	return err
}

func (w *wiring) config(context.Context) (err error) {
	doms, err := w.configDomains()
	if err != nil {
		return err
	}
	w.a.Config, err = config.New(config.Deps{Domains: doms, Entitlements: w.a.Entitlements})
	return err
}

func (w *wiring) flags(context.Context) (err error) {
	src := w.o.FlagsSource
	if src == nil {
		if src, err = w.o.FlagsFor(w.a.DB); err != nil {
			return err
		}
	}
	w.a.Flags, err = flags.New(flags.Deps{Source: src, Clock: w.a.Clock, Metrics: w.a.Obs})
	return err
}

func (w *wiring) idem(context.Context) error {
	w.a.Idem = idempotency.NewPostgres(w.a.DB, w.a.Clock, idempotency.Options{})
	return nil
}

func (w *wiring) router(context.Context) (err error) {
	routes := w.o.Routes
	if routes == nil {
		routes = router.Routes
	}
	idem, err := w.idemOptions()
	if err != nil {
		return err
	}
	if idem.RevealOnce == nil {
		idem.RevealOnce = never
	}
	if idem.ClaimOnly == nil {
		idem.ClaimOnly = never
	}
	w.a.Router, err = router.NewRegistry(routes, router.Deps{Problem: apperr.Policy{EntitlementStatus: apperr.EntitlementStatusDefault},
		Origins: w.o.Origins, Metrics: w.a.Obs, Logger: w.core.Logger(context.Background()), Level: w.st.ObsLevel, Clock: w.a.Clock,
		Idempotency: &router.IdempotencyConfig{Store: w.a.Idem, Options: idem}})
	return err
}

func never(string) bool { return false }

func (w *wiring) limiter(ctx context.Context) error {
	store := w.o.LimiterStore
	if store == nil {
		s, err := ratelimit.NewPgStore(w.a.DB)
		if err != nil {
			return err
		}
		store = s
	}
	e, err := ratelimit.New(ratelimit.Config{Clock: w.a.Clock, Store: store, Metrics: w.a.Obs})
	if err != nil {
		return err
	}
	w.a.Limiter = e
	w.a.closers = append(w.a.closers, e.Close)
	return nil
}
