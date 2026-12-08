package main

import "testing"

const syncThen = "if _, err := syncid.NextSyncID(ctx, u.tx, 1); err != nil {\n\t\treturn 0, err\n\t}\n"

func TestOrderPositive(t *testing.T) {
	af := []string{"after-sync"}
	runSeal(t, []tcase{
		{name: "audit after sync", src: syncThen + `_, _ = u.tx.Exec(ctx, auditSQL, 1, 2); return 1, nil`, want: af},
		{name: "team_counters after sync", src: syncThen + `_, _ = u.tx.Exec(ctx, "UPDATE team_counters SET next_number = next_number + 1", 1); return 1, nil`, want: af},
		{name: "issue row after sync", src: syncThen + `_, _ = u.tx.Exec(ctx, "UPDATE issues SET title = $1", 1); return 1, nil`, want: af},
		{name: "issue row lock after sync", src: syncThen + `_, _ = u.tx.Query(ctx, "SELECT id FROM issues WHERE id = $1 FOR UPDATE", 1); return 1, nil`, want: af},
		{name: "epoch bump after sync", src: syncThen + `_, _ = u.tx.Exec(ctx, "UPDATE workspaces SET roles_epoch = roles_epoch + 1"); return 1, nil`, want: af},
		{name: "status lock after sync", src: syncThen + `_, _ = u.tx.Query(ctx, "SELECT 1 FROM statuses WHERE id = $1 FOR KEY SHARE", 1); return 1, nil`, want: af},
		{name: "raw SQL allocation then audit", src: `_, _ = u.tx.Exec(ctx, "SELECT ops.next_sync_id(1)"); _, _ = u.tx.Exec(ctx, auditSQL); return 1, nil`, want: af},
		{name: "helper function", src: syncThen + `h(ctx, u.tx); return 1, nil`, extra: "func h(ctx context.Context, tx db.Tx) { _, _ = tx.Exec(ctx, auditSQL) }", want: af},
		{name: "helper chain two deep", src: syncThen + `h1(ctx, u.tx); return 1, nil`, extra: "func h1(ctx context.Context, tx db.Tx) { h2(ctx, tx) }\nfunc h2(ctx context.Context, tx db.Tx) { _, _ = tx.Exec(ctx, auditSQL) }", want: af},
		{name: "helper allocates then caller audits", src: `h(ctx, u.tx); _, _ = u.tx.Exec(ctx, auditSQL); return 1, nil`, extra: "func h(ctx context.Context, tx db.Tx) { _, _ = syncid.NextSyncID(ctx, tx, 1) }", want: []string{"after-sync", "sync-caller"}},
		{name: "method on another type", src: syncThen + `(&repo{}).write(ctx, u.tx); return 1, nil`, extra: "type repo struct{}\nfunc (r *repo) write(ctx context.Context, tx db.Tx) { _, _ = tx.Exec(ctx, auditSQL) }", want: af},
		{name: "closure called after", src: `f := func() { _, _ = u.tx.Exec(ctx, auditSQL) }; ` + syncThen + `f(); return 1, nil`, want: af},
		{name: "closure invoked in place", src: syncThen + `func() { _, _ = u.tx.Exec(ctx, auditSQL) }(); return 1, nil`, want: af},
		{name: "closure allocates", src: `func() { _, _ = syncid.NextSyncID(ctx, u.tx, 1) }(); _, _ = u.tx.Exec(ctx, auditSQL); return 1, nil`, want: af},
		{name: "deferred audit", src: syncThen + `defer func() { _, _ = u.tx.Exec(ctx, auditSQL) }(); return 1, nil`, want: af},
		{name: "branch then audit", src: `if ctx == nil { ` + syncThen + `}; _, _ = u.tx.Exec(ctx, auditSQL); return 1, nil`, want: af},
		{name: "loop second iteration", src: `for i := 0; i < 2; i++ { _, _ = u.tx.Exec(ctx, auditSQL); ` + syncThen + `}; return 1, nil`, want: []string{"after-sync", "second-allocation"}},
		{name: "switch case", src: `switch ctx { case nil: ` + syncThen + `}; _, _ = u.tx.Exec(ctx, auditSQL); return 1, nil`, want: af},
		{name: "SQL that is not constant", src: syncThen + `q := "x"; q += ctx.Err().Error(); _, _ = u.tx.Exec(ctx, q); return 1, nil`, want: []string{"sql-unprovable"}},
		{name: "concatenated constant is readable", src: syncThen + `_, _ = u.tx.Exec(ctx, "SELECT audit."+"write($1)"); return 1, nil`, want: af},
		{name: "goroutine", src: syncThen + `go func() { _, _ = u.tx.Exec(ctx, auditSQL) }(); return 1, nil`, want: []string{"goroutine"}},
		{name: "goroutine named helper", src: `go h(ctx, u.tx); return 1, nil`, extra: "func h(ctx context.Context, tx db.Tx) { _, _ = tx.Exec(ctx, auditSQL) }", want: []string{"goroutine"}},
		{name: "method value of NextSyncID", src: `f := syncid.NextSyncID; _ = f; return 1, nil`, want: []string{"func-value"}},
		{name: "interface dispatch after sync", src: syncThen + `var s iface = nil; s.Do(ctx, u.tx); return 1, nil`, extra: "type iface interface{ Do(ctx context.Context, tx db.Tx) }", want: []string{"unprovable-call"}},
		{name: "function value after sync", src: syncThen + `var g func(db.Tx); g(u.tx); return 1, nil`, want: []string{"unprovable-call"}},
		{name: "interface with the allocator signature", src: `var s alloc = nil; _, _ = s.Next(ctx, u.tx, 1); return 1, nil`, extra: "type alloc interface{ Next(context.Context, db.Tx, int) (int64, error) }", want: []string{"sync-alias"}},
		{name: "function value with the allocator signature", src: `var g func(context.Context, db.Tx, int) (int64, error); _, _ = g(ctx, u.tx, 1); return 1, nil`, want: []string{"sync-alias"}},
		{name: "statement method value after sync", src: syncThen + `f := u.tx.Exec; _ = f; return 1, nil`, want: []string{"func-value"}},
	})
}

func TestImportForms(t *testing.T) {
	runSeal(t, []tcase{
		{name: "aliased import", want: []string{"after-sync"}, src: `package events

import (
	"context"

	sy "` + mod + `/internal/platform/syncid"
)

func (u *Unit) Seal(ctx context.Context) (int64, error) {
	_, _ = sy.NextSyncID(ctx, u.tx, 1)
	_, _ = u.tx.Exec(ctx, "SELECT audit.write($1)")
	return 1, nil
}
`},
		{name: "dot import", want: []string{"after-sync"}, src: `package events

import (
	"context"

	. "` + mod + `/internal/platform/syncid"
)

func (u *Unit) Seal(ctx context.Context) (int64, error) {
	_, _ = NextSyncID(ctx, u.tx, 1)
	_, _ = u.tx.Exec(ctx, "SELECT audit.write($1)")
	return 1, nil
}
`},
	})
}

func TestBuildTagAndPromotion(t *testing.T) {
	runSeal(t, []tcase{
		{name: "build tag file", want: []string{"after-sync"}, src: `//go:build integration

package events

import (
	"context"

	"` + mod + `/internal/platform/syncid"
)

func (u *Unit) Seal(ctx context.Context) (int64, error) {
	_, _ = syncid.NextSyncID(ctx, u.tx, 1)
	_, _ = u.tx.Exec(ctx, "SELECT audit.write($1)")
	return 1, nil
}
`},
		{name: "embedded interface promoted", want: []string{"after-sync"}, src: `package events

import (
	"context"

	"` + mod + `/internal/platform/db"
	"` + mod + `/internal/platform/syncid"
)

type wrap struct{ db.Tx }

func (u *Unit) Seal(ctx context.Context) (int64, error) {
	w := wrap{u.tx}
	_, _ = syncid.NextSyncID(ctx, w, 1)
	_, _ = w.Exec(ctx, "SELECT audit.write($1)")
	return 1, nil
}
`},
	})
}

func TestOrderLimiter(t *testing.T) {
	const lim = `_, _ = u.tx.Exec(ctx, "SELECT outcome FROM ops.limiter_merge($1, $2)", 1, 2); `
	runSeal(t, []tcase{
		{name: "limiter after sync", src: syncThen + lim + `return 1, nil`, want: []string{"after-sync"}},
		{name: "audit after limiter", src: lim + `_, _ = u.tx.Exec(ctx, auditSQL); return 1, nil`, want: []string{"lock-order"}},
		{name: "issue row after limiter", src: lim + `_, _ = u.tx.Exec(ctx, "UPDATE issues SET title = $1", 1); return 1, nil`, want: []string{"lock-order"}},
		{name: "limiter after audit then sync", src: `_, _ = u.tx.Exec(ctx, auditSQL); ` + lim + syncThen + `return 1, nil`},
		{name: "limiter in a helper after sync", src: syncThen + `h(ctx, u.tx); return 1, nil`, extra: "func h(ctx context.Context, tx db.Tx) { _, _ = tx.Exec(ctx, \"SELECT ops.limiter_add_usage($1, $2)\", 1, 2) }", want: []string{"after-sync"}},
	})
}
