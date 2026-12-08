package ruleshttp

import "github.com/manish96170/draqen-api/internal/platform/bootstrap"

// Module registers the handlers of the rules operations. platform.Modules lists it: the router refuses to mount while a route of
// contract/rules.yaml has no handler.
type Module struct{}

// Name is the module name.
func (Module) Name() string { return "rules" }

// Register binds each operation id of contract/rules.yaml to its handler.
func (Module) Register(app *bootstrap.App) error {
	app.Router.Handle("ruleRegistry", RuleRegistry(app.Authz))
	return nil
}
