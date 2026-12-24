package fieldshttp

import (
	"github.com/manish96170/draqen-api/internal/fields"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
)

// DefsModule (name fields-defs, the merge module of contract/fields-defs.yaml) registers the field definition operations: the three reads and
// the five writes (createField, updateField, putFieldOptions, archiveField, restoreField). Every write is x-idempotent with stored-body replay
// (IdempotencyRoutes in idempotency.go). listFields answers 503 until the deployment sets CURSOR_KEY_REF (it does not block boot).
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
	app.Router.Handle("createField", CreateField(d))
	app.Router.Handle("updateField", PatchField(d))
	app.Router.Handle("putFieldOptions", PutOptions(d))
	app.Router.Handle("archiveField", ArchiveField(d))
	app.Router.Handle("restoreField", RestoreField(d))
	return nil
}
