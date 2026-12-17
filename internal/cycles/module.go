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

// Module (name cycles, as x-module in contract/planning-cycles.yaml) registers createCycle, getCycle, updateCycle and deleteCycle. listCycles waits for the cursor key (designed, unmounted). The other cycle operations (complete, undo,
// snapshots, capacity, review) are still designed (contract/planning-cycles-releases.yaml) and have no handler.
type Module struct {
	// CursorKey signs list cursors (at least MinCursorKey bytes, the same on every API process). OPEN (lane A): no stable server key facility exists
	// yet, so listCycles is not mounted (it stays in the designed fragment, ListCycles is ready); the key is kept for the day it mounts.
	CursorKey []byte
}

// Name is the module name.
func (Module) Name() string { return "cycles" }

// Register binds each operation id to its handler.
func (m Module) Register(app *bootstrap.App) error {
	if app.Settings == nil {
		return ErrBadDeps
	}
	store := PgStore{}
	store.CursorKey = m.CursorKey
	svc, err := New(app.DB, store, unitEvents{}, app.Authz, app.Visibility, SettingsPolicy{Settings: app.Settings, Regional: store})
	if err != nil {
		return err
	}
	d := Deps{DB: app.DB, Gate: app.Authz, Svc: svc}
	app.Router.Handle("getCycle", GetCycle(d))
	app.Router.Handle("updateCycle", UpdateCycle(d))
	app.Router.Handle("deleteCycle", DeleteCycle(d))
	app.Router.Handle("createCycle", CreateCycle(d)) // last: create ends after its audit-writing event staging (lock order step 6), and the lint walks the registrations in order
	return nil
}
