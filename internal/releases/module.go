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

// Module (name releases, as x-module in contract/planning-versions.yaml) registers the version handlers and the counters consumer. The release artefact, notes and move
// operations are still designed (contract/planning-cycles-releases.yaml) and have no handler.
type Module struct {
	// storeFor replaces the Postgres store in tests (see export_test.go); it receives the ring Register resolved (nil without the server key).
	storeFor func(r Sealer) Store
}

// store builds the version store with the shared cursor ring of the deployment. Without CURSOR_KEY_REF the ring is nil: boot succeeds and the
// two lists answer 503 until the deployment provides the key.
func (Module) store(app *bootstrap.App) PgStore {
	st := PgStore{}
	if app.Cursors != nil { // a nil *Ring in the interface would not be nil
		st.Ring = app.Cursors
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
		store = m.storeFor(st.Ring)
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
	if app.Consumers != nil {
		return app.RegisterConsumer(&RollupConsumer{Store: PgRollups{}})
	}
	return nil
}
