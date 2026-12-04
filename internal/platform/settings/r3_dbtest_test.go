//go:build dbtest

package settings_test

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

// R3-01 on the real database: whatever Set accepts, the value PostgreSQL hands back can be submitted again.
func TestAcceptedNumbersRoundTripThroughJSONB(t *testing.T) {
	r := newRig(t, nil)
	for _, v := range []string{`{"v":1e400}`, `{"v":-1e400}`, `{"v":1e-400}`, `{"v":1e399}`, `{"v":1.5e-400}`, `{"v":123456789e400}`} {
		if err := r.set(wsA, "test.layout", v); err != nil {
			t.Fatalf("%s: %v", v, err)
		}
		res, err := r.read(wsA, "test.layout", settings.Context{})
		if err != nil {
			t.Fatal(err)
		}
		r.clk.Advance(61e9)
		r.eng.Invalidate(wsA)
		if err := r.set(wsA, "test.layout", string(res.Value)); err != nil {
			t.Fatalf("the stored form of %s (%d bytes) must be accepted again: %v", v, len(res.Value), err)
		}
	}
}

// OWNER PROPOSAL (R3, pre-existing, not a regression): a repeatable-read reader opened before a commit consumes a shared cache entry filled after it.
// Repro: open a read-only repeatable-read transaction, commit `false` elsewhere, fill the cache with a fresh read, Resolve inside the old transaction:
// it returns the newer `false` although its snapshot holds `true`. Publishing is guarded (an old snapshot never fills the cache, see
// TestOldSnapshotDoesNotPoisonTheCache); consuming is not, because the isolation level of a transaction is unknown without a statement and a cache hit
// has none. The fix needs db.TxInfo to carry the isolation level (db is not owned by this unit); then Cacheable() must be false for anything above read
// committed. Remove the skip when it lands.
func TestOldSnapshotMustNotConsumeANewerCacheEntry(t *testing.T) {
	if os.Getenv("U20_R3_REPRO") == "" {
		t.Skip("owner proposal: needs db.TxInfo.Isolation (see the comment); set U20_R3_REPRO=1 to run the repro; staleness is bounded by the TTL and the data is committed")
	}
	r := newRig(t, nil)
	const k = "comments.allow_threads"
	err := r.dbh.WithTx(r.ctx(wsA), db.TxOptions{ReadOnly: true, Isolation: pgx.RepeatableRead}, func(ctx context.Context, tx db.Tx) error {
		if err := r.set(wsA, k, `false`); err != nil {
			return err
		}
		if _, err := r.read(wsA, k, settings.Context{}); err != nil { // fills the cache with the newer value
			return err
		}
		res, err := r.eng.Resolve(ctx, tx, wsA, k, settings.Context{})
		if err != nil || string(res.Value) != "true" {
			t.Errorf("the old snapshot must see its own value true, got %s %v", res.Value, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
