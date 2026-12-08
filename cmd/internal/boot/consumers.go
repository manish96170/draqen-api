package boot

import (
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// ErrNoConsumers: the App has no consumer registry (a profile that never dispatches events).
var ErrNoConsumers = errors.New("boot: the App has no events consumer registry")

// SealConsumers ends registration on the App's registry. It runs after Plan.Build, so every module registered its consumers first; a consumer
// registered later is refused. A queue with no consumer delivers nothing: its deliveries are permanent failures, never a silent ack.
func SealConsumers(app *bootstrap.App) (*events.ConsumerRegistry, error) {
	if app == nil || app.Consumers == nil {
		return nil, ErrNoConsumers
	}
	app.Consumers.Seal()
	return app.Consumers, nil
}

// Events is what a worker's events role runs: the dispatcher, the catch-up loop (nil when it is off) and the config the dispatcher was built with.
type Events struct {
	Dispatcher *events.Dispatcher
	CatchUp    *CatchUp
	Config     events.DispatcherConfig
}

// EventsWiring builds the dispatcher of an events worker over the sealed registry of the App and the spill resolver of the plan's object store.
// OnCatchUp, the CatchUpDue loop and the one shared CatchUpLimiter are wired together or not at all (B50-19): only when EVENTS_CATCHUP is
// explicitly true and the sealed registry has a consumer on an events queue. The limiter is built here, once, and injected into the dispatcher
// (this process has one pool and one dispatcher; a second dispatcher on the pool must be given the same limiter).
func EventsWiring(app *bootstrap.App, plan *Plan) (*Events, error) {
	reg, err := SealConsumers(app)
	if err != nil {
		return nil, err
	}
	cfg := events.DispatcherConfig{DB: app.DB, Metrics: app.Obs, Registry: reg, Resolve: bootstrap.NewSpillResolver(plan.Options.Objects)}
	var cu *CatchUp
	if plan.CatchUp.Enabled && hasConsumers(reg) {
		cu = NewCatchUp(nil, 0, plan.Options.Out, app.Obs)
		cfg.OnCatchUp, cfg.Limiter, cfg.MaxCatchUps = cu.Signal, events.NewCatchUpLimiter(plan.CatchUp.Max), plan.CatchUp.Max
	}
	d, err := events.NewDispatcher(cfg)
	if err != nil {
		return nil, err
	}
	if cu != nil {
		cu.d = d
	}
	return &Events{Dispatcher: d, CatchUp: cu, Config: cfg}, nil
}

func hasConsumers(reg *events.ConsumerRegistry) bool {
	for _, q := range EventQueues() {
		if len(reg.For(q)) > 0 {
			return true
		}
	}
	return false
}
