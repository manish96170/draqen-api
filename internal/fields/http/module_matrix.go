package fieldshttp

import (
	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/fields"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
)

// MatrixModule (name fields-matrix, the merge module of contract/fields-matrix.yaml) registers the field config operations that have a
// production happy path today: getFieldConfigMatrix, validateFieldConfigDraft and listFieldConfigVersions.
//
// putFieldConfigCells, publishFieldConfigDraft, discardFieldConfigDraft and restoreFieldConfigVersion are built and tested but not mounted
// (they stay in the designed fragment contract/fields.yaml): putFieldConfigCells and publishFieldConfigDraft are idempotent and no
// Idempotency-Key replay is wired in boot (lane A), and every draft write needs the config engine with the domain "fields", which boot does not
// pass (bootstrap.Options.Domains). The service is built without an engine, so a write could not succeed even if mounted (ErrNoEngine).
// getRoleFieldAccess needs authz.FieldMatrix (F02) and stays designed. listFieldConfigVersions answers 503 until CURSOR_KEY_REF is set.
type MatrixModule struct{}

// Name is the module name.
func (MatrixModule) Name() string { return "fields-matrix" }

// Register binds each mounted operation id to its handler.
func (MatrixModule) Register(app *bootstrap.App) error {
	dom, err := fieldcfg.NewDomain(fieldcfg.DomainDeps{Store: fieldcfg.PgStore{}, Defaults: fields.DefaultChecker{}, Jobs: fieldcfg.PgJobs{}, Entitlements: app.Entitlements})
	if err != nil {
		return err
	}
	svc, err := fieldcfg.NewMatrixService(fieldcfg.MatrixDeps{Authz: app.Authz, Domain: dom, Entitlements: app.Entitlements})
	if err != nil {
		return err
	}
	md := MatrixDeps{DB: app.DB, Gate: app.Authz, Svc: svc}
	if app.Cursors != nil {
		md.Cursors = app.Cursors
	}
	d, err := NewMatrixDeps(md)
	if err != nil {
		return err
	}
	app.Router.Handle("getFieldConfigMatrix", GetFieldConfigMatrix(d))
	app.Router.Handle("validateFieldConfigDraft", ValidateFieldConfigDraft(d))
	app.Router.Handle("listFieldConfigVersions", ListFieldConfigVersions(d))
	return nil
}
