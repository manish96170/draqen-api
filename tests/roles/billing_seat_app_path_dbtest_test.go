//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/billing"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// The tenant path of claimed work (db.Claim, RunAsApp, the events dispatcher) is the app pool with app.set_context, as draqen_app. This pins what the seat
// functions do on that path: current_user is draqen_app and the call is refused, while the same call as draqen_worker works. Open owner item of F25-U05-pg.
func TestSeatLedgerOnTheTenantJobPath(t *testing.T) {
	e := setup(t)
	tx, done := inRole(e, t, "draqen_app", wsA.String())
	defer done()
	var who string
	if err := tx.QueryRow(context.Background(), `SELECT current_user::text`).Scan(&who); err != nil || who != "draqen_app" {
		t.Fatalf("current_user %q %v", who, err)
	}
	ctx := db.WithTxInfo(context.Background(), db.TxInfo{Workspace: wsA, Q: db.QuerierOfTx(tx), Writes: true})
	_, err := billing.PgSeatStore{}.Head(ctx, wsA)
	if sqlState(err) != "42501" {
		t.Errorf("seat store as draqen_app: %v, want 42501 (no EXECUTE)", err)
	}
	if _, err := appendSeat(e, t, wsA, "seat:path:1"); err != nil {
		t.Errorf("same call as draqen_worker: %v", err)
	}
}
