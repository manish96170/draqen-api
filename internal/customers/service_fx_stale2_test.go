package customers

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// P1-4: the event key follows the monotonic settings version, not the content hash: A, B, A gives three keys.
func TestFXEventKeyIsTheSettingsVersion(t *testing.T) {
	ws := wsRebase
	a1 := EventFXRatesUpdated(ws, 1, "USD", "2026-11-01", 1, "hashA", 0, "USD", "")
	b2 := EventFXRatesUpdated(ws, 2, "USD", "2026-11-01", 1, "hashB", 0, "USD", "hashA")
	a3 := EventFXRatesUpdated(ws, 3, "USD", "2026-11-01", 1, "hashA", 0, "USD", "hashB")
	k1 := a1.IdempotencyKey
	k2 := b2.IdempotencyKey
	k3 := a3.IdempotencyKey
	if k1 == k2 || k2 == k3 || k1 == k3 {
		t.Fatalf("%s %s %s", k1, k2, k3)
	}
	if a3.Payload.(map[string]any)["fx_version"] != "hashA" {
		t.Fatal("the content hash stays in the payload")
	}
}

// P2-1: a write that leaves a customer with ARR in a currency without a rate raises the notice (deduplicated by the notifier), and queues no rebase.
func TestMissingRateNoticeFromTheWritePath(t *testing.T) {
	f := newFakeFX("USD")
	tableOf(t, f, "USD", map[string]string{"EUR": "0.9"})
	s := &Service{opt: Options{FX: f, Notifier: f, Enqueue: f.enqueue}}
	gbp, usd, eur := "GBP", "USD", "EUR"
	arr := int64(100)
	tx := &testkit.Tx{}
	for _, c := range []Customer{{WorkspaceID: wsRebase, ARRCents: &arr, Currency: &usd}, {WorkspaceID: wsRebase, ARRCents: &arr, Currency: &eur}} {
		c := c
		if err := s.rebase(context.Background(), tx, &c, true); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.Notices) != 0 {
		t.Fatalf("a rated currency raised a notice: %v", f.Notices)
	}
	for i := 0; i < 3; i++ {
		c := Customer{WorkspaceID: wsRebase, ARRCents: &arr, Currency: &gbp}
		if err := s.rebase(context.Background(), tx, &c, true); err != nil {
			t.Fatal(err)
		}
		if c.ARRBaseCents != nil || c.ARRBaseFX == nil {
			t.Fatal("no rate: null base, stamped version")
		}
	}
	if len(f.Notices) != 1 || f.Notices[0] != FXNoticeKey(wsRebase) || len(f.Enqueued) != 5 { // one per-edit rebase each (round 2 P2-1)
		t.Fatalf("notices %v enqueued %v", f.Notices, f.Enqueued)
	}
}
