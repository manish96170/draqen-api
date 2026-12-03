//go:build dbtest

package audit_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// rewrite is the strongest attacker the database can host: it changes the action of every row from seq `from` on and recomputes the whole chain and
// the head with the public formula, so the database alone is self-consistent again.
func (r *rig) rewrite(t *testing.T, ws uuid.UUID, from int64) {
	t.Helper()
	ctx := context.Background()
	rows, err := r.e.admin.Query(ctx, `SELECT id, created_at, workspace_id, payload_hash, actor_type, actor_id, on_behalf_of_user_id, action, level, category, target_type, target_id, outcome, metadata, workspace_seq, row_hash FROM audit_log WHERE workspace_id=$1 AND workspace_seq >= $2-1 ORDER BY workspace_seq`, ws, from)
	if err != nil {
		t.Fatal(err)
	}
	var prev []byte
	var last int64
	tx, _ := r.e.admin.Begin(ctx)
	defer tx.Rollback(ctx)
	_, _ = tx.Exec(ctx, `ALTER TABLE audit_log DISABLE TRIGGER USER`)
	for rows.Next() {
		var x audit.Row
		if err := rows.Scan(&x.ID, &x.CreatedAt, &x.WorkspaceID, &x.PayloadHash, &x.ActorType, &x.ActorID, &x.OnBehalfOfUserID, &x.Action, &x.Level, &x.Category, &x.TargetType, &x.TargetID, &x.Outcome, &x.Metadata, &x.Seq, &x.RowHash); err != nil {
			t.Fatal(err)
		}
		if x.Seq < from {
			prev = x.RowHash
			continue
		}
		x.Action = "forged." + x.Action
		h, err := x.Hash(prev, x.Seq)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE audit_log SET action=$1, prev_hash=$2, row_hash=$3 WHERE id=$4 AND created_at=$5`, x.Action, prev, h, x.ID, x.CreatedAt); err != nil {
			t.Fatal(err)
		}
		prev, last = h, x.Seq
	}
	rows.Close()
	if _, err := tx.Exec(ctx, `UPDATE audit_chain_heads SET last_seq=$2, last_hash=$3 WHERE workspace_id=$1`, ws, last, prev); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) anchored(t *testing.T, n int, retention time.Duration) (uuid.UUID, *audit.Anchorer) {
	t.Helper()
	ws := uuid.New()
	r.seal(t, ws, n)
	a := r.anchorer(t, r.store, retention)
	if _, err := a.AnchorWorkspace(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	return ws, a
}

// The anchor is the trust root: damage to the evidence itself, in the database or in the store, is reported as an anchor mismatch.
func TestAnchorEvidenceTamperIsDetected(t *testing.T) {
	ctx := context.Background()
	v := func(r *rig) audit.Verifier { return audit.Verifier{Store: r.store, CheckHead: true} }
	cases := map[string]func(r *rig, ws uuid.UUID){
		"object deleted": func(r *rig, ws uuid.UUID) {
			_ = r.store.Delete(ctx, objectstore.Audit, fmt.Sprintf("anchors/%s/2026/12/03/10.json", ws))
		},
		"object altered": func(r *rig, ws uuid.UUID) {
			_, _ = r.store.Put(ctx, objectstore.Audit, fmt.Sprintf("anchors/%s/2026/12/03/10.json", ws), strings.NewReader("{}"), objectstore.PutOpts{})
		},
		"object planted without a row": func(r *rig, ws uuid.UUID) {
			_, _ = r.store.Put(ctx, objectstore.Audit, fmt.Sprintf("anchors/%s/2026/12/03/11.json", ws), strings.NewReader("{}"), objectstore.PutOpts{})
		},
		"row root edited": func(r *rig, ws uuid.UUID) {
			r.e.attackAnchors(t, `UPDATE audit_anchors SET root_hash = decode(repeat('cd', 32), 'hex') WHERE workspace_id = $1`, ws)
		},
		"row deleted": func(r *rig, ws uuid.UUID) {
			r.e.attackAnchors(t, `DELETE FROM audit_anchors WHERE workspace_id = $1`, ws)
		},
		"chain rewritten up to the anchor": func(r *rig, ws uuid.UUID) { r.rewrite(t, ws, 4) },
	}
	for name, do := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			ws, _ := r.anchored(t, 6, 0)
			verifyOK(t, r.e, ws, v(r))
			do(r, ws)
			rep, err := v(r).VerifyDB(ctx, r.e.openDB(t), ws)
			if err == nil || rep.OK() || !rep.AnchorMismatch {
				t.Fatalf("want an anchor mismatch: %v %+v", err, rep)
			}
		})
	}
}

// An attacker who also rewrites the anchor row makes the database self-consistent: only the store (StoreChecked) can show it, and the report says
// when the store was not compared.
func TestRewrittenChainAndAnchorRowPassWithoutTheStore(t *testing.T) {
	r := newRig(t)
	ws, _ := r.anchored(t, 6, 0)
	r.rewrite(t, ws, 4)
	r.e.attackAnchors(t, `UPDATE audit_anchors a SET root_hash = l.row_hash FROM audit_log l WHERE a.workspace_id = $1 AND l.workspace_id = $1 AND l.workspace_seq = a.seq_to`, ws)
	if rep := verifyOK(t, r.e, ws, audit.Verifier{CheckHead: true}); rep.StoreChecked {
		t.Fatal("must report that the store was not compared")
	}
	if rep, err := (audit.Verifier{Store: r.store, CheckHead: true}).VerifyDB(context.Background(), r.e.openDB(t), ws); err == nil || !rep.AnchorMismatch {
		t.Fatalf("the store must show it: %v %+v", err, rep)
	}
}

// RESIDUAL, pinned on purpose: rows sealed after the last anchor are protected only by the database. An attacker who rewrites them and the head is
// not seen until the next anchor covers them. The anchor interval (one hour) bounds the window.
func TestResidualRewriteAfterTheLastAnchorIsNotDetected(t *testing.T) {
	r := newRig(t)
	ws, _ := r.anchored(t, 4, 0)
	r.seal(t, ws, 3)
	r.rewrite(t, ws, 5)
	verifyOK(t, r.e, ws, audit.Verifier{Store: r.store, CheckHead: true})
}

// Rows removed at the tail are seen through the anchor even without the head.
func TestTailDeletionAfterAnchorIsDetected(t *testing.T) {
	r := newRig(t)
	ws, _ := r.anchored(t, 5, 0)
	r.e.attack(t, `DELETE FROM audit_log WHERE workspace_id = $1 AND workspace_seq = 5`, ws)
	rep, err := (audit.Verifier{Store: r.store}).VerifyDB(context.Background(), r.e.openDB(t), ws)
	if err == nil || !rep.AnchorMismatch || rep.FirstBadSeq != 5 {
		t.Fatalf("%v %+v", err, rep)
	}
}

// Retention may drop the oldest prefix up to a written anchor: the chain then starts at seq 4 and its prev_hash is the anchor root. Without that
// anchor, or with another root, the removal is a defect. The sealer goes on after a purge, even after every row is gone.
func TestPurgedPrefixNeedsItsAnchor(t *testing.T) {
	r := newRig(t)
	ws, a := r.anchored(t, 3, 0)
	r.seal(t, ws, 3)
	r.e.attack(t, `DELETE FROM audit_log WHERE workspace_id = $1 AND workspace_seq <= 3`, ws)
	verifyOK(t, r.e, ws, audit.Verifier{Store: r.store, CheckHead: true})
	r.e.attackAnchors(t, `UPDATE audit_anchors SET root_hash = decode(repeat('ee', 32), 'hex') WHERE workspace_id = $1`, ws)
	if rep, err := (audit.Verifier{}).VerifyDB(context.Background(), r.e.openDB(t), ws); err == nil || rep.FirstBadSeq != 4 {
		t.Fatalf("%v %+v", err, rep)
	}
	_ = a
	ws2, _ := r.anchored(t, 3, 0)
	r.e.attack(t, `DELETE FROM audit_log WHERE workspace_id = $1`, ws2)
	r.e.seed(t, ws2, 2, 1)
	if rows, _, err := r.e.sealer(t, 0, r.clk).SealWorkspace(context.Background(), ws2); err != nil || rows != 2 {
		t.Fatalf("sealing after a full purge: %d %v", rows, err)
	}
	verifyOK(t, r.e, ws2, audit.Verifier{Store: r.store, CheckHead: true})
}
