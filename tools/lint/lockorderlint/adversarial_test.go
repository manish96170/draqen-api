package main

import "testing"

// Adversarial cases of the review of PR 35 (F00-U62). A bad case requires at least one finding; a good case requires none.
func TestAdversarialOrder(t *testing.T) {
	const alloc = `_, _ = syncid.NextSyncID(ctx, u.tx, 1); `
	const audit = `_, _ = u.tx.Exec(ctx, auditSQL); `
	cases := []struct {
		name, body, extra string
		bad               bool
	}{
		{"direct-audit", alloc + audit + `return 1,nil`, "", true},
		{"helper-after", alloc + `h(ctx,u.tx); return 1,nil`, `func h(ctx context.Context, tx db.Tx) { _, _ = tx.Exec(ctx,auditSQL) }`, true},
		{"closure-after", `f := func(){ ` + audit + ` }; ` + alloc + `f(); return 1,nil`, "", true},
		{"defer-after", `defer func(){ ` + audit + ` }(); ` + alloc + `return 1,nil`, "", true},
		{"defer-lifo-unsafe", `defer func(){ ` + audit + ` }(); defer func(){ ` + alloc + ` }(); return 1,nil`, "", true},
		{"defer-lifo-safe", `defer func(){ ` + alloc + ` }(); defer func(){ ` + audit + ` }(); return 1,nil`, "", false},
		{"goroutine-after", alloc + `go func(){ ` + audit + ` }(); return 1,nil`, "", true},
		{"interface-after", alloc + `var x iface; x.Do(ctx,u.tx); return 1,nil`, `type iface interface { Do(context.Context,db.Tx) }`, true},
		{"method-value-after", alloc + `f := u.tx.Exec; _,_ = f(ctx,auditSQL); return 1,nil`, "", true},
		{"function-variable-after", `f := func(){ ` + audit + ` }; ` + alloc + `f(); return 1,nil`, "", true},
		{"generic-helper-after", alloc + `h[db.Tx](ctx,u.tx); return 1,nil`, `func h[T db.Tx](ctx context.Context, tx T) { _,_ = tx.Exec(ctx,auditSQL) }`, true},
		{"early-return-safe", `if ctx == nil { ` + alloc + `return 1,nil }; ` + audit + `return 1,nil`, "", false},
		{"early-return-unsafe", `if ctx == nil { return 0,nil }; ` + alloc + audit + `return 1,nil`, "", true},
		{"dead-closure-safe", alloc + `f := func(){ ` + audit + ` }; _ = f; return 1,nil`, "", false},
		{"closure-created-before-called-before-safe", `f := func(){ ` + alloc + ` }; ` + audit + `f(); return 1,nil`, "", false},
		{"team-after-sync", alloc + `_,_ = u.tx.Exec(ctx,"UPDATE team_counters SET next_number=next_number+1"); return 1,nil`, "", true},
		{"authz-version-after-sync", alloc + `_,_ = u.tx.Exec(ctx,"UPDATE workspaces SET authz_version=authz_version+1"); return 1,nil`, "", true},
		{"domain-after-sync", alloc + `_,_ = u.tx.Exec(ctx,"UPDATE comments SET body='x'"); return 1,nil`, "", true},
		{"read-after-sync", alloc + `_,_ = u.tx.Exec(ctx,"SELECT 1"); return 1,nil`, "", true},
		{"second-allocation", alloc + alloc + `return 1,nil`, "", true},
		{"allocation-per-row", `for i:=0;i<10;i++ { ` + alloc + `}; return 1,nil`, "", true},
		{"issue-before-team", `_,_ = u.tx.Exec(ctx,"UPDATE issues SET title='x'"); _,_ = u.tx.Exec(ctx,"UPDATE team_counters SET next_number=next_number+1"); return 1,nil`, "", true},
		{"consumer-combined", `_,_ = u.tx.Exec(ctx,"UPDATE consumer_inbox SET processed_at=now()"); ` + alloc + `return 1,nil`, "", true},
		{"private-state-sync", `_,_ = u.tx.Exec(ctx,"UPDATE notifications_read SET read_at=now()"); ` + alloc + `return 1,nil`, "", true},
		{"audit-chain-head-after-sync", alloc + `_,_ = u.tx.Exec(ctx,"UPDATE audit_chain_heads SET last_seq=last_seq+1"); return 1,nil`, "", true},
		{"sql-with-schema-quoted", alloc + `_,_ = u.tx.Exec(ctx,"UPDATE \"public\".\"team_counters\" SET next_number=1"); return 1,nil`, "", true},
		{"quoted-issues-after-sync", alloc + `_,_ = u.tx.Exec(ctx,"UPDATE \"issues\" SET title='x'"); return 1,nil`, "", true},
		{"qualified-audit-spacing", alloc + `_,_ = u.tx.Exec(ctx,"SELECT audit . write($1::text,$2::text,$3::text,$4::text,$5::uuid,$6::jsonb)","x","x","x","x",nil,"{}"); return 1,nil`, "", true},
		{"literal-team-name-safe", alloc + `_,_ = u.tx.Exec(ctx,"INSERT INTO outbox(id,workspace_id,sync_id,seq,type,entity_type,entity_id,ordering_key,topics,envelope,idempotency_key) VALUES ($1,$2,$3,0,$4,$5,$6,'team_counters',$7,$8,$9)"); return 1,nil`, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := scan(t, map[string]string{"internal/platform/events/seal.go": sealHead + c.body + "\n}\n" + c.extra})
			if err != nil {
				t.Fatalf("scan error: %v", err)
			}
			t.Logf("bad=%t findings=%v", c.bad, got)
			if (len(got) > 0) != c.bad {
				t.Errorf("unexpected findings=%v for bad=%t", got, c.bad)
			}
		})
	}
}

func TestAdversarialDispatch(t *testing.T) {
	const sealer = `package events
import (
 "context"
 "github.com/manish96170/draqen-api/internal/platform/syncid"
)
func (u *Unit) Seal(ctx context.Context) (int64,error) { return syncid.NextSyncID(ctx,u.tx,1) }
`
	cases := []struct {
		name, src string
		bad       bool
	}{
		{"interface-hidden-allocation", svcHead + `
type worker interface { Do(context.Context) }
type impl struct { e events.Emitter }
func (w impl) Do(ctx context.Context) { _,_ = w.e.Seal(ctx) }
func H(ctx context.Context, e events.Emitter) { var w worker = impl{e}; w.Do(ctx); _ = e.Emit(ctx,events.Event{}) }
`, true},
		// other may be the transaction the unit holds: nothing in the signature separates them, so the tool cannot prove it independent.
		{"parameter-tx-may-alias", svcHead + `
func H(ctx context.Context, e events.Emitter, other db.Tx) { _,_ = e.Seal(ctx); _,_ = other.Exec(ctx,"SELECT audit.write($1)") }
`, true},
		{"fresh-tx-is-independent", svcHead + `
func H(ctx context.Context, e events.Emitter, d db.DB) { _,_ = e.Seal(ctx); _ = d.WithTx(ctx, func(ctx context.Context, tx db.Tx) error { _,err := tx.Exec(ctx,"SELECT audit.write($1)"); return err }) }
`, false},
		{"alias-import", `package svc
import (
 "context"
 ev "github.com/manish96170/draqen-api/internal/platform/events"
)
func H(ctx context.Context,e ev.Emitter) { _,_ = e.Seal(ctx); _ = e.Emit(ctx,ev.Event{}) }
`, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := scan(t, map[string]string{"internal/svc/x.go": c.src, "internal/platform/events/seal.go": sealer})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("bad=%t findings=%v", c.bad, got)
			if (len(got) > 0) != c.bad {
				t.Errorf("unexpected findings=%v for bad=%t", got, c.bad)
			}
		})
	}
}
