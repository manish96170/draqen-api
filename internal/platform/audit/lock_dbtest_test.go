//go:build dbtest

package audit_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// noLock accepts the lock option and reports no retention in the receipt (a store that ignores the option).
type noLock struct{ objectstore.Store }

func (s noLock) Put(ctx context.Context, b objectstore.Bucket, k string, r io.Reader, o objectstore.PutOpts) (objectstore.Info, error) {
	info, err := s.Store.Put(ctx, b, k, r, o)
	info.RetainUntil = time.Time{}
	return info, err
}

// The retention is required (one year at least) unless the deployment names its sink a WORM sink; the receipt, not the request, decides; a
// mismatching receipt leaves the anchor pending; an unlocked sink is visible to a verifier that requires the lock.
func TestRetentionIsRequiredAndTheReceiptIsChecked(t *testing.T) {
	r := newRig(t)
	d := r.e.openDB(t)
	for name, c := range map[string]audit.AnchorConfig{
		"none": {Store: r.store}, "too short": {Store: r.store, Retention: 24 * time.Hour}, "no store": {Retention: audit.MinRetention}, "negative": {Store: r.store, Retention: -1, WORMSink: true},
	} {
		if _, err := audit.NewAnchorer(d, c); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	ws := uuid.New()
	r.seal(t, ws, 2)
	if _, err := r.anchorer(t, noLock{r.store}, audit.MinRetention).AnchorWorkspace(context.Background(), ws); !errors.Is(err, audit.ErrLockReceipt) || r.anchorStatus(t, ws) != "pending" {
		t.Fatalf("a receipt without the retention was accepted: %v %q", err, r.anchorStatus(t, ws))
	}
	ws2, _ := r.anchored(t, 2, 0) // WORM sink: written, not locked
	if _, err := (audit.Verifier{Store: r.store, RequireLock: true}).VerifyDB(context.Background(), d, ws2); err == nil {
		t.Fatal("an unlocked anchor passed a verifier that requires the lock")
	}
	ws3, _ := r.anchored(t, 2, audit.MinRetention)
	if rep := verifyOK(t, r.e, ws3, audit.Verifier{Store: r.store, RequireLock: true}); rep.AnchorsChecked != 1 {
		t.Fatalf("%+v", rep)
	}
}
