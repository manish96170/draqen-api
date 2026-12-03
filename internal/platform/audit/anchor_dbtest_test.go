//go:build dbtest

package audit_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

var t0 = time.Date(2026, 12, 3, 10, 15, 0, 0, time.UTC)

type rig struct {
	e     *env
	clk   *clock.FakeClock
	store *objectstore.Fake
}

func newRig(t *testing.T) *rig {
	t.Helper()
	clk := clock.Fake(t0)
	st, err := objectstore.NewFake(clk, objectstore.FullCaps())
	if err != nil {
		t.Fatal(err)
	}
	return &rig{e: sharedEnv(t), clk: clk, store: st}
}

// anchorer builds the anchor writer; retention 0 means the minimum, because there is no unlocked mode. A test that deletes or overwrites an
// anchor object first moves the clock past the lock (r.unlock).
func (r *rig) anchorer(t *testing.T, s objectstore.Store, retention time.Duration) *audit.Anchorer {
	t.Helper()
	if retention == 0 {
		retention = audit.MinRetention
	}
	a, err := audit.NewAnchorer(r.e.openDB(t), audit.AnchorConfig{Config: audit.Config{Clock: r.clk}, Store: s, Retention: retention})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func (r *rig) unlock() { r.clk.Advance(audit.MinRetention + time.Hour) }

func (r *rig) seal(t *testing.T, ws uuid.UUID, n int) {
	t.Helper()
	r.e.seed(t, ws, n, 1)
	if _, _, err := r.e.sealer(t, 0, r.clk).SealWorkspace(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) body(t *testing.T, key string) []byte {
	t.Helper()
	rc, _, err := r.store.Get(context.Background(), objectstore.Audit, key, objectstore.GetOpts{})
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	b, _ := io.ReadAll(rc)
	return b
}

func (r *rig) head(t *testing.T, ws uuid.UUID, seq int64) string {
	t.Helper()
	var h []byte
	if err := r.e.admin.QueryRow(context.Background(), `SELECT row_hash FROM audit_log WHERE workspace_id=$1 AND workspace_seq=$2`, ws, seq).Scan(&h); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h)
}

// The anchor covers sealed rows only: later unsealed rows are not in it. The object is the canonical body of the spec, byte for byte, under the
// spec key, with an object lock; the row records the receipt and the verifier compares the two.
func TestAnchorCoversSealedRowsOnly(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	r.seal(t, ws, 5)
	r.e.seed(t, ws, 3, 1)
	a := r.anchorer(t, r.store, audit.MinRetention)
	if wrote, err := a.AnchorWorkspace(context.Background(), ws); err != nil || !wrote {
		t.Fatalf("wrote=%v err=%v", wrote, err)
	}
	key := fmt.Sprintf("anchors/%s/2026/12/03/10.json", ws)
	want := fmt.Sprintf(`{"anchored_at":"2026-12-03T10:15:00.000000Z","prev_anchor_hash":null,"root_hash":"%s","seq_from":1,"seq_to":5,"v":1,"workspace_id":"%s"}`, r.head(t, ws, 5), ws)
	if got := string(r.body(t, key)); got != want {
		t.Fatalf("body\n got %s\nwant %s", got, want)
	}
	var status string
	var count int64
	var lock *time.Time
	if err := r.e.admin.QueryRow(context.Background(), `SELECT status, row_count, object_lock_until FROM audit_anchors WHERE workspace_id=$1`, ws).Scan(&status, &count, &lock); err != nil || status != "written" || count != 5 || lock == nil || !lock.Equal(t0.Add(audit.MinRetention)) {
		t.Fatalf("%s %d %v %v", status, count, lock, err)
	}
	if wrote, err := a.AnchorWorkspace(context.Background(), ws); err != nil || wrote {
		t.Fatalf("nothing sealed since: wrote=%v err=%v", wrote, err)
	}
	rep := verifyOK(t, r.e, ws, audit.Verifier{Store: r.store, CheckHead: true})
	if rep.AnchorsChecked != 1 || !rep.StoreChecked {
		t.Fatalf("%+v", rep)
	}
}

// Anchors chain: the second holds the sha256 of the first body, starts after it, and a second anchor in the same hour waits for the next hour.
func TestAnchorsChainAndOnePerHour(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	r.seal(t, ws, 3)
	a := r.anchorer(t, r.store, 0)
	if _, err := a.AnchorWorkspace(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	first := r.body(t, fmt.Sprintf("anchors/%s/2026/12/03/10.json", ws))
	r.seal(t, ws, 2)
	if wrote, err := a.AnchorWorkspace(context.Background(), ws); err != nil || wrote {
		t.Fatalf("same hour: wrote=%v err=%v", wrote, err)
	}
	r.clk.Advance(time.Hour)
	if wrote, err := a.AnchorWorkspace(context.Background(), ws); err != nil || !wrote {
		t.Fatalf("next hour: wrote=%v err=%v", wrote, err)
	}
	sum := sha256.Sum256(first)
	want := fmt.Sprintf(`{"anchored_at":"2026-12-03T11:15:00.000000Z","prev_anchor_hash":"%x","root_hash":"%s","seq_from":4,"seq_to":5,"v":1,"workspace_id":"%s"}`, sum, r.head(t, ws, 5), ws)
	if got := r.body(t, fmt.Sprintf("anchors/%s/2026/12/03/11.json", ws)); !bytes.Equal(got, []byte(want)) {
		t.Fatalf("second body\n got %s\nwant %s", got, want)
	}
	if rep := verifyOK(t, r.e, ws, audit.Verifier{Store: r.store, CheckHead: true}); rep.AnchorsChecked != 2 {
		t.Fatalf("%+v", rep)
	}
}
