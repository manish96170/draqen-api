package filter

import "github.com/manish96170/draqen-api/internal/platform/bootstrap"

// Module (name filters, as x-module of contract/views-search-registry.yaml) registers the handlers of getFilterRegistry (views-search-registry.yaml), parseQuery and validateFilter (views-search-filters.yaml).
// suggestFilterValues stays designed in contract/views-search.yaml: no value source has a visibility-safe production reader yet.
type Module struct{}

// Name is the module name.
func (Module) Name() string { return "filters" }

// Register binds each operation id to its handler.
func (Module) Register(app *bootstrap.App) error {
	d := Deps{DB: app.DB, Gate: app.Authz, Defs: PgCustomFields{Gate: app.Authz}}
	app.Router.Handle("getFilterRegistry", GetFilterRegistry(d))
	app.Router.Handle("parseQuery", ParseQuery(d))
	app.Router.Handle("validateFilter", ValidateFilter(d))
	return nil
}
