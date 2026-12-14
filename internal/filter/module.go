package filter

import "github.com/manish96170/draqen-api/internal/platform/bootstrap"

// Module (name filters, as x-module of contract/views-search-registry.yaml) registers the handler of getFilterRegistry. The other operations of
// contract/views-search.yaml are still designed and have no handler.
type Module struct{}

// Name is the module name.
func (Module) Name() string { return "filters" }

// Register binds each operation id to its handler.
func (Module) Register(app *bootstrap.App) error {
	app.Router.Handle("getFilterRegistry", GetFilterRegistry(Deps{DB: app.DB, Gate: app.Authz, Defs: PgCustomFields{Gate: app.Authz}}))
	return nil
}
