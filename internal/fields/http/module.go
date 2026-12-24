package fieldshttp

import (
	"github.com/manish96170/draqen-api/internal/fields"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
)

// DefsModule (name fields-defs, the merge module of contract/fields-defs.yaml) registers the field definition operations that have a production
// happy path and need no Idempotency-Key: listFields, getField and getFieldUsage.
//
// Every write (createField, updateField, putFieldOptions, archiveField, restoreField) is built and tested but not mounted: the generated routes
// are idempotent and no IdemStoreBody mode is wired in boot (lane A), so the registry would refuse to start; they stay in the designed fragment
// contract/fields.yaml. listFields answers 503 until the deployment sets CURSOR_KEY_REF (it does not block boot).
type DefsModule struct{}

// Name is the module name.
func (DefsModule) Name() string { return "fields-defs" }

// Register binds each mounted operation id to its handler.
func (DefsModule) Register(app *bootstrap.App) error {
	dd := fields.Deps{Authz: app.Authz, Store: fields.PgStore{}, Bump: fields.PgBumper{}, Emit: fields.PgEmitter{}, Limits: app.Entitlements}
	if app.Cursors != nil {
		dd.Cursors = app.Cursors
	}
	svc, err := fields.New(dd)
	if err != nil {
		return err
	}
	d, err := NewDefDeps(DefDeps{DB: app.DB, Gate: app.Authz, Svc: svc})
	if err != nil {
		return err
	}
	app.Router.Handle("listFields", ListFields(d))
	app.Router.Handle("getField", GetField(d))
	app.Router.Handle("getFieldUsage", GetFieldUsage(d))
	return nil
}
