package issueviews

import "github.com/manish96170/draqen-api/internal/platform/bootstrap"

// Module (name issue-views, as the contract module) registers the handlers of the per-user display override operations of contract/issue-views-display.yaml. The other
// issue-views operations are still designed (contract/issue-views.yaml) and have no handler.
type Module struct{}

// Name is the module name.
func (Module) Name() string { return "issue-views" }

// Register binds each operation id to its handler.
func (Module) Register(app *bootstrap.App) error {
	d := Deps{DB: app.DB, Gate: app.Authz, Store: PgDisplayStore{}}
	app.Router.Handle("getViewMeDisplay", GetViewMeDisplay(d))
	app.Router.Handle("putViewMeDisplay", PutViewMeDisplay(d))
	app.Router.Handle("deleteViewMeDisplay", DeleteViewMeDisplay(d))
	return nil
}
