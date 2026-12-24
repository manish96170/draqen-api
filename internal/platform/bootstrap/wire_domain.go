package bootstrap

import (
	"errors"
	"fmt"

	"github.com/manish96170/draqen-api/internal/platform/config"
)

// ConfigDomainModule is implemented by a module that owns a config.Domain plug-in ("workflow", "fields", "roles", "rules", "blueprint").
// ConfigDomains runs once, before Register, when the config engine is built, so the engine knows every domain before any request. app holds
// what was wired before the config step (DB, Authz, Entitlements, Settings, Events, Idem, Router and the rest, except Config itself).
// A domain also listed in Options.Domains, or declared by two modules, is a boot error (config.New reports it as ErrUnknownDomain).
type ConfigDomainModule interface {
	Module
	ConfigDomains(app *App) ([]config.Domain, error)
}

func (w *wiring) configDomains() ([]config.Domain, error) {
	doms := append([]config.Domain(nil), w.o.Domains...)
	var errs []error
	for _, m := range w.mods {
		cm, ok := m.(ConfigDomainModule)
		if !ok {
			continue
		}
		name, _ := nameOf(m)
		d, err := declaredDomains(cm, w.a)
		if err != nil {
			errs = append(errs, fmt.Errorf("module %q: %w", name, err))
			continue
		}
		doms = append(doms, d...)
	}
	return doms, errors.Join(errs...)
}

func declaredDomains(m ConfigDomainModule, app *App) (out []config.Domain, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("ConfigDomains panicked: %v", r)
		}
	}()
	return m.ConfigDomains(app)
}
