package workflowhttp

import (
	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

// domain builds the config domain "workflow". It reads the services of app lazily: ConfigDomains runs before Register, while app.Config is nil.
// The SLA write-through and the category recompute have no production adapter yet (UnavailableSLA, UnavailableRecompute), so a publish that
// changes an SLA pause flag or a status category fails closed and rolls back whole.
func domain(app *bootstrap.App) (*publish.Domain, error) {
	return publish.NewDomain(publish.DomainDeps{Store: publish.PgStore{}, SLA: publish.UnavailableSLA{}, Recompute: publish.UnavailableRecompute{},
		Modes: engine.SettingsMode{Settings: app.Settings}, Gates: gates.Launch(gates.Deps{}), Entitlements: app.Entitlements})
}

// ConfigDomains declares the config domain "workflow" for the engine boot builds.
func (LifecycleModule) ConfigDomains(app *bootstrap.App) ([]config.Domain, error) {
	dom, err := domain(app)
	if err != nil {
		return nil, err
	}
	return []config.Domain{dom}, nil
}
