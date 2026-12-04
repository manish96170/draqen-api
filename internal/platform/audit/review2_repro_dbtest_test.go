//go:build dbtest

package audit_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// Review round 2 repros (F00-U64 R2-B01 to R2-M03), from the reviewer's probes. Each asserts the safe behaviour and failed on head f307003.

func TestR2TwoAnchorsFullPurge(t *testing.T) {
	r := newRig(t)
	ws, a := r.anchored(t, 3, 0)
	r.seal(t, ws, 2)
	r.clk.Advance(time.Hour)
	if ok, err := a.AnchorWorkspace(context.Background(), ws); err != nil || !ok {
		t.Fatalf("second anchor: %v %v", ok, err)
	}
	r.e.attack(t, `DELETE FROM audit_log WHERE workspace_id=$1`, ws)
	if rep, err := (audit.Verifier{Store: r.store, CheckHead: true}).VerifyDB(context.Background(), r.e.openDB(t), ws); err != nil {
		t.Fatalf("valid multi-anchor full purge rejected: %v %+v", err, rep)
	}
}
func TestR2NoAnchorReportsUnanchored(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	r.seal(t, ws, 3)
	rep, err := (audit.Verifier{Store: r.store, CheckHead: true}).VerifyDB(context.Background(), r.e.openDB(t), ws)
	if err != nil || rep.UnanchoredRows != 3 {
		t.Fatalf("expected 3 unanchored: %v %+v", err, rep)
	}
}
func TestR2DemoteAndHideLockedVersion(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	r.seal(t, ws, 5)
	s := newVerStore(r.store)
	if ok, err := r.anchorer(t, s, audit.MinRetention).AnchorWorkspace(context.Background(), ws); err != nil || !ok {
		t.Fatal(ok, err)
	}
	r.rewrite(t, ws, 2)
	r.e.attackAnchors(t, `UPDATE audit_anchors a SET status='pending', s3_version_id=NULL, root_hash=l.row_hash FROM audit_log l WHERE a.workspace_id=$1 AND l.workspace_id=$1 AND l.workspace_seq=a.seq_to`, ws)
	key := fmt.Sprintf("anchors/%s/2026/12/03/10.json", ws)
	s.deleted[key] = true
	rep, err := (audit.Verifier{Store: s, CheckHead: true, RequireLock: true}).VerifyDB(context.Background(), r.e.openDB(t), ws)
	if err == nil {
		t.Fatalf("forged anchored chain accepted behind delete marker: %+v", rep)
	}
}
func TestR2StructuredPayloadBypass(t *testing.T) {
	r := newRig(t)
	ws := filled(t, r, 2)
	_, err := r.e.admin.Exec(context.Background(), `UPDATE audit_payloads SET actor_label='forged', after='{"x":1}' WHERE workspace_id=$1`, ws)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := appVerify(t, r, ws, payloadVerifier(r))
	if err == nil {
		t.Fatalf("tampered payload treated as unavailable, no integrity error: %+v", rep)
	}
}

func TestR2ValidLongDecimalMetadata(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	ctx := context.Background()
	tx, err := r.e.app.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `SELECT app.set_context($1,$2,'internal','user')`, ws, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `SELECT audit.write('test.decimal','log','success','issue',$1,'{"v":1.00000000000000000000000000000000000000000000000000000}')`, uuid.New()); err != nil {
		t.Fatalf("writer rejected: %v", err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	n, _, err := r.e.sealer(t, 0, r.clk).SealWorkspace(ctx, ws)
	if err != nil || n != 1 {
		t.Fatalf("accepted metadata poisoned sealing: n=%d err=%v", n, err)
	}
}

func TestR2MutableSinkAsWORM(t *testing.T) {
	r := newRig(t)
	mutable, err := objectstore.NewFake(r.clk, ports.NewCaps([]ports.Cap{objectstore.CapConditionalPut}, nil))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]audit.AnchorConfig{"no retention": {Store: r.store}, "mutable store with a year": {Store: mutable, Retention: audit.MinRetention}, "mutable store, no retention": {Store: mutable}} {
		c.Config = audit.Config{Clock: r.clk}
		if _, err := audit.NewAnchorer(r.e.openDB(t), c); err == nil {
			t.Errorf("%s: an anchor writer for a store that cannot lock was accepted", name)
		}
	}
}
