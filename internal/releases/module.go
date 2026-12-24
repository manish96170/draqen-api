package releases

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// unitEvents stages events on the Unit of the transaction (events.From); the pre-commit hook of the transaction seals it.
type unitEvents struct{}

func (unitEvents) Emit(ctx context.Context, tx db.Tx, ev events.Event) error {
	return events.From(tx).Emit(ctx, ev)
}

// SyncOf returns the sync id the transaction of tx allocated, 0 when it staged no event. Call it after the transaction committed.
func SyncOf(tx db.Tx) int64 {
	id, _ := events.From(tx).SyncID()
	return id
}

// Module (name releases, as x-module in contract/planning-versions.yaml) registers the version handlers. The release artefact, notes and move
// operations are still designed (contract/planning-cycles-releases.yaml) and have no handler.
type Module struct {
	// CursorKey signs list cursors (at least MinCursorKey bytes, the same on every API process). Empty: Register derives the key of purpose
	// "releases" from the server key of the deployment (CURSOR_KEY_REF); without it the two list operations answer 503 (fail closed).
	CursorKey []byte

	// storeFor replaces the Postgres store in tests (see export_test.go); it receives the cursor key the module resolved.
	storeFor func(key []byte) Store
}

// store builds the version store with its cursor key: the explicit one, else the key derived from the server key of the deployment. A failed
// derivation leaves the key empty: the lists answer 503 until the deployment provides CURSOR_KEY_REF.
func (m Module) store(app *bootstrap.App) PgStore {
	st := PgStore{}
	st.CursorKey = m.CursorKey
	if len(st.CursorKey) == 0 {
		st.CursorKey, _ = app.DeriveKey("releases")
	}
	return st
}

// Name is the module name.
func (Module) Name() string { return "releases" }

// Register binds each operation id to its handler.
func (m Module) Register(app *bootstrap.App) error {
	st := m.store(app)
	var store Store = st
	if m.storeFor != nil {
		store = m.storeFor(st.CursorKey)
	}
	svc := &Versions{Store: store, Events: unitEvents{}, Vis: app.Visibility}
	if app.Settings != nil {
		svc.WithPageCap(SettingsPageCap{Settings: app.Settings})
	}
	d := Deps{DB: app.DB, Gate: app.Authz, Svc: svc}
	app.Router.Handle("listVersions", ListVersions(d))
	app.Router.Handle("createVersion", CreateVersion(d))
	app.Router.Handle("getPlanningVersion", GetPlanningVersion(d))
	app.Router.Handle("updateVersion", UpdateVersion(d))
	app.Router.Handle("deleteVersion", DeleteVersion(d))
	app.Router.Handle("listVersionIssues", ListVersionIssues(d))
	return nil
}
