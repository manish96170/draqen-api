package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

type fakeDomain struct{ name string }

func (d fakeDomain) Name() string { return d.name }
func (fakeDomain) Snapshot(context.Context, db.Querier, uuid.UUID, config.Subject) (json.RawMessage, error) {
	return nil, nil
}
func (fakeDomain) Validate(context.Context, db.Querier, uuid.UUID, config.Subject, json.RawMessage) (config.Validation, error) {
	return config.Validation{}, nil
}
func (fakeDomain) Apply(context.Context, db.Tx, *events.Unit, uuid.UUID, config.Subject, json.RawMessage, json.RawMessage) (config.Applied, error) {
	return config.Applied{}, nil
}
func (fakeDomain) EntitlementKey() string { return "" }

type domMod struct {
	name   string
	doms   []config.Domain
	err    error
	boom   bool
	seen   **App
	cfgNil *bool
}

func (m domMod) Name() string        { return m.name }
func (m domMod) Register(*App) error { return nil }
func (m domMod) ConfigDomains(app *App) ([]config.Domain, error) {
	if m.boom {
		panic("boom")
	}
	if m.seen != nil {
		*m.seen = app
	}
	if m.cfgNil != nil {
		*m.cfgNil = app.Config == nil
	}
	return m.doms, m.err
}

func buildDom(o Options, mods ...Module) error {
	a, err := BuildWith(context.Background(), o, db.ProfileAPI, mods...)
	if a != nil {
		_ = a.Close(context.Background())
	}
	return err
}

func TestConfigDomainsComeFromModules(t *testing.T) {
	var seen *App
	var cfgNil bool
	m := domMod{name: "workflow", doms: []config.Domain{fakeDomain{"workflow"}}, seen: &seen, cfgNil: &cfgNil}
	if err := buildDom(fullOptions(apiEnv()), m); err != nil {
		t.Fatal(err)
	}
	if seen == nil || seen.Entitlements == nil || seen.DB == nil || !cfgNil {
		t.Fatalf("the module sees the services built before the config step and no Config yet: %+v", seen)
	}
}

func TestConfigDomainErrors(t *testing.T) {
	cause := errors.New("no store")
	o := fullOptions(apiEnv())
	o.Domains = []config.Domain{fakeDomain{"rules"}}
	cases := map[string]struct {
		mods []Module
		want string
	}{
		"module error":    {[]Module{domMod{name: "a", err: cause}}, `module "a": no store`},
		"panic":           {[]Module{domMod{name: "a", boom: true}}, `module "a": ConfigDomains panicked: boom`},
		"twice":           {[]Module{domMod{name: "a", doms: []config.Domain{fakeDomain{"workflow"}}}, domMod{name: "b", doms: []config.Domain{fakeDomain{"workflow"}}}}, `"workflow"`},
		"also in Options": {[]Module{domMod{name: "a", doms: []config.Domain{fakeDomain{"rules"}}}}, `"rules"`},
		"unknown name":    {[]Module{domMod{name: "a", doms: []config.Domain{fakeDomain{"nope"}}}}, `"nope"`},
	}
	for name, c := range cases {
		if err := buildDom(o, c.mods...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
}
