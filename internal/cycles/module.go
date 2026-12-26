package cycles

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

// Module (name cycles, as x-module in contract/planning-cycles.yaml) registers listCycles, createCycle, getCycle, updateCycle, deleteCycle, previewCycleCompletion, getCycleCapacity and putCycleCapacity (the replay of the
// put is declared by IdempotencyRoutes). The other cycle operations (complete (handler CompleteCycle exists, unmounted), undo,
// snapshots, review) are still designed (contract/planning-cycles-releases.yaml) and have no handler.
//
// List cursors are sealed by the shared ring of the deployment (App.Cursors, CURSOR_KEY_REF); without it listCycles answers 503 (fail closed).
type Module struct{}

// Name is the module name.
func (Module) Name() string { return "cycles" }

// Register binds each operation id to its handler.
func (m Module) Register(app *bootstrap.App) error {
	if app.Settings == nil {
		return ErrBadDeps
	}
	store := PgStore{}
	if app.Cursors != nil { // a nil *Ring in the interface would not be nil
		store.Ring = app.Cursors
	}
	svc, err := New(app.DB, store, unitEvents{}, app.Authz, app.Visibility, SettingsPolicy{Settings: app.Settings, Regional: store})
	if err != nil {
		return err
	}
	svc.WithPageCap(SettingsPageCap{Settings: app.Settings})
	comps := PgCompletions{}
	if app.Cursors != nil {
		comps.Ring = app.Cursors
	}
	svc.WithCompletions(comps) // the preview is read only; the mover and the job queue (complete, rollover) are not wired until the issues module offers BatchSetCycle
	svc.WithCapacity(PgCapacity{}, SettingsCapacity{Settings: app.Settings})
	d := Deps{DB: app.DB, Gate: app.Authz, Svc: svc}
	app.Router.Handle("listCycles", ListCycles(d))
	app.Router.Handle("getCycle", GetCycle(d))
	app.Router.Handle("updateCycle", UpdateCycle(d))
	app.Router.Handle("deleteCycle", DeleteCycle(d))
	app.Router.Handle("previewCycleCompletion", PreviewCycleCompletion(d))
	app.Router.Handle("getCycleCapacity", GetCycleCapacity(d))
	app.Router.Handle("putCycleCapacity", PutCycleCapacity(d))
	app.Router.Handle("createCycle", CreateCycle(d)) // last: create ends after its audit-writing event staging (lock order step 6), and the lint walks the registrations in order
	return nil
}
