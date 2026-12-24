package fieldshttp

import (
	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/fields"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/config"
)

// MatrixModule (name fields-matrix, the merge module of contract/fields-matrix.yaml) registers the field config operations: getFieldConfigMatrix,
// validateFieldConfigDraft, listFieldConfigVersions and the writes putFieldConfigCells, discardFieldConfigDraft and
// restoreFieldConfigVersion. It declares the config domain "fields" (ConfigDomains) and the stored-body replay of the idempotent writes.
// publishFieldConfigDraft is built and tested but stays designed: lockorderlint cannot follow its engine publish chain (it reports the call chain as
// too deep), and the lint allow list may not be edited from this unit. getRoleFieldAccess needs authz.FieldMatrix (F02) and stays designed. listFieldConfigVersions answers 503 until CURSOR_KEY_REF is set.
type MatrixModule struct{}

// Name is the module name.
func (MatrixModule) Name() string { return "fields-matrix" }

// Register binds each mounted operation id to its handler.
func (MatrixModule) Register(app *bootstrap.App) error {
	dom, err := domain(app)
	if err != nil {
		return err
	}
	svc, err := fieldcfg.NewMatrixService(fieldcfg.MatrixDeps{Authz: app.Authz, Engine: app.Config, Domain: dom, Entitlements: app.Entitlements})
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
	app.Router.Handle("putFieldConfigCells", PutFieldConfigCells(d))
	app.Router.Handle("discardFieldConfigDraft", DiscardFieldConfigDraft(d))
	app.Router.Handle("restoreFieldConfigVersion", RestoreFieldConfigVersion(d))
	return nil
}

func domain(app *bootstrap.App) (*fieldcfg.Domain, error) {
	return fieldcfg.NewDomain(fieldcfg.DomainDeps{Store: fieldcfg.PgStore{}, Defaults: fields.DefaultChecker{}, Jobs: fieldcfg.PgJobs{}, Entitlements: app.Entitlements})
}

// ConfigDomains declares the config domain "fields" for the engine boot builds.
func (MatrixModule) ConfigDomains(app *bootstrap.App) ([]config.Domain, error) {
	dom, err := domain(app)
	if err != nil {
		return nil, err
	}
	return []config.Domain{dom}, nil
}
