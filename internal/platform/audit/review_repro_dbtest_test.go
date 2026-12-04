//go:build dbtest

package audit_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// Review round 1 repros (F00-U64 review B01 to B08, M01 to M04). Each asserts the correct behaviour and failed on head e363424.

func TestReviewDuplicateSameID(t *testing.T) {
	r := newRig(t)
	ws, _ := r.anchored(t, 4, 0)
	r.e.attack(t, `INSERT INTO audit_log SELECT id, created_at + interval '1 microsecond', workspace_id, workspace_seq, prev_hash, row_hash, payload_hash, sealed_at, actor_type, actor_id, on_behalf_of_user_id, session_id, elevation_id, action, level, category, target_type, target_id, outcome, request_id, metadata FROM audit_log WHERE workspace_id=$1 AND workspace_seq=2`, ws)
	for _, page := range []int{5000, 1, 2, 3} {
		if rep, err := (audit.Verifier{Store: r.store, PageSize: page, CheckHead: true}).VerifyDB(context.Background(), r.e.openDB(t), ws); err == nil {
			t.Fatalf("page %d: duplicate row silently accepted: %+v", page, rep)
		}
	}
}

func TestReviewDemotedAnchor(t *testing.T) {
	for _, st := range []string{"pending", "failed"} {
		r := newRig(t)
		ws, _ := r.anchored(t, 5, 0)
		r.rewrite(t, ws, 2)
		r.e.attackAnchors(t, `UPDATE audit_anchors SET status='`+st+`' WHERE workspace_id=$1`, ws)
		if rep, err := (audit.Verifier{Store: r.store, CheckHead: true}).VerifyDB(context.Background(), r.e.openDB(t), ws); err == nil {
			t.Fatalf("%s: rewritten anchored chain accepted after demotion: %+v", st, rep)
		}
	}
}

func TestReviewFullyPurged(t *testing.T) {
	r := newRig(t)
	ws, _ := r.anchored(t, 3, 0)
	r.e.attack(t, `DELETE FROM audit_log WHERE workspace_id=$1`, ws)
	if rep, err := (audit.Verifier{Store: r.store, CheckHead: true}).VerifyDB(context.Background(), r.e.openDB(t), ws); err != nil {
		t.Fatalf("valid full anchored purge rejected: %v %+v", err, rep)
	}
}

func TestReviewPermittedDecimalVersion(t *testing.T) {
	e := sharedEnv(t)
	ctx := context.Background()
	for _, v := range []string{`1`, `1.0`, `1.00`, `1e0`, `10e-1`} {
		ws := uuid.New()
		tx, err := e.app.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(ctx, `SELECT app.set_context($1,$2,'internal','user')`, ws, uuid.New()); err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(ctx, `SELECT audit.write('test.decimal','log','success','issue',$1,'{"v":`+v+`}')`, uuid.New()); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if n, _, err := e.sealer(t, 0, clock.System()).SealWorkspace(ctx, ws); err != nil || n != 1 {
			t.Fatalf("v=%s: a valid audit.write prevents sealing: n=%d err=%v", v, n, err)
		}
	}
}

func TestReviewDefaultLock(t *testing.T) {
	r := newRig(t)
	if _, err := audit.NewAnchorer(r.e.openDB(t), audit.AnchorConfig{Config: audit.Config{Clock: r.clk}, Store: r.store}); err == nil {
		t.Fatal("an anchor writer without retention and without an explicit WORM sink was accepted")
	}
}

func TestReviewPoisonStarvation(t *testing.T) {
	e := sharedEnv(t)
	ctx := context.Background()
	good := uuid.New()
	for range 3 {
		bad := uuid.New()
		tx, _ := e.app.Begin(ctx)
		_, _ = tx.Exec(ctx, `SELECT app.set_context($1,$2,'internal','user')`, bad, uuid.New())
		_, _ = tx.Exec(ctx, `SELECT audit.write('test.poison','log','success','issue',$1,'{"v":1}')`, uuid.New())
		_ = tx.Commit(ctx)
		e.attack(t, `UPDATE audit_log SET metadata = '{"v":1.5}' WHERE workspace_id = $1`, bad)
	}
	e.seed(t, good, 1, 1)
	s, err := audit.NewSealer(e.openDB(t), audit.Config{MaxWorkspaces: 1})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = s.Run(ctx)
	if e.count(t, `SELECT count(*) FROM audit_log WHERE workspace_id=$1 AND sealed_at IS NOT NULL`, good) != 1 {
		t.Fatal("healthy workspace unsealed: older failing workspaces consume every slot")
	}
}

// Registry only: the rows describe the two ticks; they do not show that anything runs them (see TestEverySchedulerIsBuiltWithTheAuditTicks).
func TestAuditJobKindsAreRegistered(t *testing.T) {
	e := sharedEnv(t)
	if e.count(t, `SELECT count(*) FROM job_kinds WHERE key IN ('audit.seal','system.audit_seal') AND cadence='hourly' AND enabled`) == 0 {
		t.Fatal("no enabled hourly audit sealer job kind exists")
	}
}

// Every page size, boundary included, verifies a clean chain of 6 rows (the page loop read one row too many in a draft of the fix).
func TestVerifyPagesAtEveryBoundary(t *testing.T) {
	r := newRig(t)
	ws, _ := r.anchored(t, 6, 0)
	for page := 1; page <= 7; page++ {
		if rep, err := (audit.Verifier{Store: r.store, PageSize: page, CheckHead: true}).VerifyDB(context.Background(), r.e.openDB(t), ws); err != nil || rep.RowsChecked != 6 {
			t.Fatalf("page %d: %v %+v", page, err, rep)
		}
	}
}
