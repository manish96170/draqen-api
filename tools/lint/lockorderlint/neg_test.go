package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestOrderNegative(t *testing.T) {
	runSeal(t, []tcase{
		{name: "audit then allocation then outbox insert", src: `_, _ = u.tx.Exec(ctx, auditSQL); ` + syncThen + `_, _ = u.tx.Exec(ctx, "INSERT INTO outbox (id) VALUES ($1)", 1); _, _ = u.tx.Query(ctx, "SELECT 1 FROM issues"); return 1, nil`},
		{name: "same-named function of another package", src: `_, _ = other.NextSyncID(ctx, nil, 1); _, _ = u.tx.Exec(ctx, auditSQL); return 1, nil`},
		{name: "allocation in a branch that returns", src: `if ctx == nil { ` + syncThen + `return 1, nil }; _, _ = u.tx.Exec(ctx, auditSQL); return 1, nil`},
		{name: "separate transactions in WithTx closures", src: `var d db.DB; _ = d.WithTx(ctx, func(ctx context.Context, tx db.Tx) error { _, err := syncid.NextSyncID(ctx, tx, 1); return err }); _ = d.WithTx(ctx, func(ctx context.Context, tx db.Tx) error { _, err := tx.Exec(ctx, auditSQL); return err }); return 1, nil`},
		{name: "history insert through helper", src: syncThen + `h(ctx, u.tx); return 1, nil`, extra: "func h(ctx context.Context, tx db.Tx) { _, _ = tx.Exec(ctx, \"INSERT INTO change_log (id) VALUES ($1)\", 1) }"},
		{name: "interface call without a transaction", src: syncThen + `var s iface; s.Do(ctx); return 1, nil`, extra: "type iface interface{ Do(ctx context.Context) }"},
	})
}

func TestSealerAndCallers(t *testing.T) {
	cases := []struct {
		name, src string
		want      string
	}{
		{"handler allocates", svcHead + "func H(ctx context.Context, tx db.Tx) { _, _ = syncid.NextSyncID(ctx, tx, 1) }", "sync-caller"},
		{"raw SQL allocation in a handler", svcHead + "func H(ctx context.Context, tx db.Tx) { _, _ = tx.Exec(ctx, \"SELECT ops.next_sync_id(1)\") }", "sync-caller"},
		{"Seal before Emit through the interface", svcHead + "func H(ctx context.Context, e events.Emitter) { _, _ = e.Seal(ctx); _ = e.Emit(ctx, events.Event{}) }", "after-sync"},
		{"Seal before Emit on the unit", svcHead + "func H(ctx context.Context, e *events.Unit) { _, _ = e.Seal(ctx); _ = e.Emit(ctx, events.Event{}) }", "after-sync"},
		{"Emit then Seal", svcHead + "func H(ctx context.Context, e events.Emitter) { _ = e.Emit(ctx, events.Event{}); _, _ = e.Seal(ctx) }", ""},
	}
	for _, c := range cases {
		got, err := scan(t, map[string]string{"internal/svc/x.go": c.src, "internal/platform/events/seal.go": "package events\n\nimport (\n\t\"context\"\n\n\t\"" + mod + "/internal/platform/syncid\"\n)\n\nfunc (u *Unit) Seal(ctx context.Context) (int64, error) { return syncid.NextSyncID(ctx, u.tx, 1) }\n"})
		if err != nil || strings.Join(got, ",") != c.want {
			t.Errorf("%s: got %v (%v) want %q", c.name, got, err, c.want)
		}
	}
}

func TestMalformedInput(t *testing.T) {
	if _, err := scan(t, map[string]string{"internal/svc/x.go": "package svc\nfunc ("}); err == nil {
		t.Error("an unparseable file must be an error, not a pass")
	}
	for name, src := range map[string]string{
		"unknown types":  "package svc\n\nimport \"nowhere/pkg\"\n\nfunc F() { pkg.X(1); var a undefined; a.B() }\n",
		"empty function": "package svc\n\nfunc F() {}\n",
		"only a type":    "package svc\n\ntype T struct{ f func() }\n\nfunc (t T) G() { t.f() }\n",
		"label and goto": "package svc\n\nfunc F() {\nL:\n\tfor {\n\t\tbreak L\n\t}\n}\n",
	} {
		if got, err := scan(t, map[string]string{"internal/svc/x.go": src}); err != nil || len(got) != 0 {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	if got, err := scan(t, nil); err != nil || len(got) != 0 {
		t.Errorf("stubs only: %v %v", got, err)
	}
}

func TestRepoClean(t *testing.T) {
	out, err := run("../../..")
	if err != nil || len(out) != 0 {
		t.Fatalf("%v %v", out, err)
	}
}

// TestMutationMovesAllocationEarlier copies the real events package, moves the allocation of Unit.Seal in front of its callers' audit
// path (a call of Emit before Seal becomes Seal before Emit) and expects findings.
func TestMutationMovesAllocationEarlier(t *testing.T) {
	if _, err := exec.LookPath("cp"); err != nil {
		t.Skip("cp not available")
	}
	root := t.TempDir()
	for _, d := range []string{"internal", "go.mod"} {
		if out, err := exec.Command("cp", "-R", filepath.Join("../../..", d), root).CombinedOutput(); err != nil {
			t.Fatalf("copy: %s", out)
		}
	}
	p := filepath.Join(root, "internal/platform/events/seal.go")
	b, _ := os.ReadFile(p)
	src := string(b)
	const anchor = "\tid, err := syncid.NextSyncID(ctx, u.tx, 1)"
	if !strings.Contains(src, anchor) {
		t.Fatal("anchor of Seal moved: update the mutation")
	}
	mut := strings.Replace(src, anchor, "\t_, _ = u.tx.Exec(ctx, \"SELECT ops.next_sync_id(1)\")\n\t_ = u.writeAudit(ctx, AuditRow{})\n"+anchor, 1)
	if err := os.WriteFile(p, []byte(mut), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := run(root)
	if err != nil {
		t.Fatal(err)
	}
	var rules []string
	for _, f := range out {
		rules = append(rules, f.Rule)
	}
	if !strings.Contains(strings.Join(rules, ","), "after-sync") {
		t.Fatalf("mutation not killed: %v", out)
	}
}
