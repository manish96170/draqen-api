package fieldshttp

import (
	"github.com/manish96170/draqen-api/internal/fields"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
)

// DefsModule (name fields-defs, the merge module of contract/fields-defs.yaml) registers the field definition operations that have a production
// happy path: listFields, getField, updateField, putFieldOptions, archiveField, restoreField and getFieldUsage.
//
// createField is built and tested (CreateField) but not mounted: it is x-idempotent and no IdemStoreBody route is wired in boot, so a retry
// could not replay its response (lane A). Its operation stays in the designed fragment contract/fields.yaml. listFields answers 503 until the
// deployment sets CURSOR_KEY_REF.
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
	app.Router.Handle("updateField", PatchField(d))
	app.Router.Handle("putFieldOptions", PutOptions(d))
	app.Router.Handle("archiveField", ArchiveField(d))
	app.Router.Handle("restoreField", RestoreField(d))
	return nil
}
