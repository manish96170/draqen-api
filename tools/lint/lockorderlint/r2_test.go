package main

import "testing"

func TestSecondPassControlFlow(t *testing.T) {
	const a = `_,_ = syncid.NextSyncID(ctx,u.tx,1); `
	const w = `_,_ = u.tx.Exec(ctx,auditSQL); `
	cases := []struct {
		name, body, extra string
		bad               bool
	}{
		{"helper", a + `h(ctx,u.tx); return 1,nil`, `func h(ctx context.Context, tx db.Tx){ _,_ = tx.Exec(ctx,auditSQL) }`, true},
		{"closure", `f := func(){` + w + `}; ` + a + `f(); return 1,nil`, "", true},
		{"defer-branch-unsafe", `if ctx == nil { defer func(){}() } else { defer func(){` + w + `}() }; defer func(){` + a + `}(); return 1,nil`, "", true},
		{"defer-branch-safe", `if ctx == nil { defer func(){` + w + `}() } else { defer func(){}() }; defer func(){` + a + `}(); return 1,nil`, "", true},
		{"defer-safe", `defer func(){` + a + `}(); defer func(){` + w + `}(); return 1,nil`, "", false},
		{"goroutine", a + `go func(){` + w + `}(); return 1,nil`, "", true},
		{"method-value", a + `f:=u.tx.Exec; _,_=f(ctx,auditSQL); return 1,nil`, "", true},
		{"generic", a + `h[db.Tx](ctx,u.tx); return 1,nil`, `func h[T db.Tx](ctx context.Context, tx T){ _,_=tx.Exec(ctx,auditSQL) }`, true},
		{"loop", `for range []int{1,2} { ` + a + ` }; return 1,nil`, "", true},
		{"team", a + `_,_=u.tx.Exec(ctx,"UPDATE team_counters SET next_number=1"); return 1,nil`, "", true},
		{"authz", a + `_,_=u.tx.Exec(ctx,"UPDATE workspaces SET authz_version=1"); return 1,nil`, "", true},
		{"private", `_,_=u.tx.Exec(ctx,"UPDATE notifications_read SET read_at=now()"); ` + a + `return 1,nil`, "", true},
		{"return-safe", `if ctx==nil { ` + a + `return 1,nil }; ` + w + `return 1,nil`, "", false},
		{"return-unsafe", `if ctx==nil {return 1,nil}; ` + a + w + `return 1,nil`, "", true},
		{"panic-defer", `defer func(){` + w + `}(); ` + a + `panic("oops")`, "", true},
		{"panic-recovered-helper", `h(ctx,u.tx); ` + w + `return 1,nil`, `func h(ctx context.Context, tx db.Tx){ defer func(){_ = recover()}(); _,_ = syncid.NextSyncID(ctx,tx,1); panic("x") }`, true},
		{"panic-recovered-closure", `func(){defer func(){_ = recover()}(); ` + a + `panic("x")}(); ` + w + `return 1,nil`, "", true},
		{"nested-defer-unsafe", `defer func(){ defer func(){` + w + `}() }(); defer func(){` + a + `}(); return 1,nil`, "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := scan(t, map[string]string{"internal/platform/events/seal.go": sealHead + c.body + "\n}\n" + c.extra})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("wantBad=%v findings=%v", c.bad, got)
			if (len(got) > 0) != c.bad {
				t.Errorf("unexpected findings=%v", got)
			}
		})
	}
}

func TestSecondPassTaggedAlternatives(t *testing.T) {
	got, err := scan(t, map[string]string{
		"internal/platform/events/seal.go": sealHead + `_,_ = syncid.NextSyncID(ctx,u.tx,1); h(ctx,u.tx); return 1,nil }`,
		"internal/platform/events/a_special.go": `//go:build special

package events
import ("context"; "github.com/manish96170/draqen-api/internal/platform/db")
func h(context.Context,db.Tx) {}`,
		"internal/platform/events/z_default.go": `//go:build !special

package events
import ("context"; "github.com/manish96170/draqen-api/internal/platform/db")
func h(ctx context.Context,tx db.Tx) { _,_=tx.Exec(ctx,"SELECT audit.write($1)") }`,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("findings=%v", got)
	if len(got) == 0 {
		t.Error("missed default-build audit after allocation")
	}
}
