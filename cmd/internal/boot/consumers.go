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

// EventsDispatcher builds the dispatcher of an events worker over the sealed registry of the App and the spill resolver of the plan's object
// store. OnCatchUp and CatchUpDue are not wired here (F00-U118 is their prerequisite, not their wiring).
func EventsDispatcher(app *bootstrap.App, plan *Plan) (*events.Dispatcher, error) {
	reg, err := SealConsumers(app)
	if err != nil {
		return nil, err
	}
	return events.NewDispatcher(events.DispatcherConfig{DB: app.DB, Metrics: app.Obs, Registry: reg, Resolve: bootstrap.NewSpillResolver(plan.Options.Objects)})
}
