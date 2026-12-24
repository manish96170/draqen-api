//go:build dbtest

package customers_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

func TestHealthExplainStoredOnlyAndKeys(t *testing.T) {
	r, c := healthRig(t, "hexp")
	e, err := r.svc.ExplainHealth(r.ctx, r.actor("viewer"), c.String())
	if err != nil || e.Enabled || len(keys(t, e)) != 1 {
		t.Fatalf("%+v %v", e, err)
	}
	r.put(t, "admin", cfgIn(true))
	if e, _ = r.svc.ExplainHealth(r.ctx, r.actor("viewer"), c.String()); !e.Enabled || e.Score != nil || len(keys(t, e)) != 1 {
		t.Fatalf("enabled but uncomputed: %v", keys(t, e))
	}
	if err = r.runHealth(t, customers.HealthPayload{Mode: "workspace"}); err != nil {
		t.Fatal(err)
	}
	r.owner(t, `UPDATE issues SET customer_id = '`+c.String()+`' WHERE id = md5(':WS:i1')::uuid`) // a new signal source: the read must NOT recompute
	e, err = r.svc.ExplainHealth(r.ctx, r.actor("viewer"), c.String())
	if err != nil {
		t.Fatal(err)
	}
	m := keys(t, e)
	for _, k := range []string{"enabled", "score", "band", "computed_at", "window_days", "signals", "missing"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing %s", k)
		}
	}
	var sig map[string]map[string]json.RawMessage
	_ = json.Unmarshal(m["signals"], &sig)
	if len(sig) != 3 || sig["csat"] != nil || string(m["missing"]) != `["csat"]` {
		t.Fatalf("signals %s missing %s", m["signals"], m["missing"])
	}
	for name, s := range sig {
		if len(s) != 3 {
			t.Errorf("%s keys %v", name, s)
		}
	}
	if _, err = r.svc.ExplainHealth(r.ctx, r.actor("nogrant"), c.String()); err == nil {
		t.Error("nogrant read")
	}
	if _, err = r.svc.ExplainHealth(r.ctx, r.actor("viewer"), uuid.NewString()); code(err) != string(apperr.CodeNotFound) {
		t.Errorf("missing %v", err)
	}
}

func TestHealthQD14RestrictedIssuesAreNotCounted(t *testing.T) {
	r, c := healthRig(t, "hqd14")
	r.seedSLA(t)
	r.put(t, "admin", cfgIn(true))
	for i := 1; i <= 5; i++ {
		r.breachCust(t, i, c, "breached")
	}
	r.owner(t, `INSERT INTO security_levels (id, workspace_id, key, name, created_by_id) VALUES (md5(':WS:sl')::uuid, ':WS:', 'secret', '{"en":"S"}', '`+r.user("admin").String()+`');
ALTER TABLE issues DISABLE TRIGGER issues_security_guard; UPDATE issues SET security_level_id = md5(':WS:sl')::uuid WHERE id IN (md5(':WS:ci1')::uuid, md5(':WS:ci2')::uuid); ALTER TABLE issues ENABLE TRIGGER issues_security_guard`)
	if err := r.runHealth(t, customers.HealthPayload{Mode: "customer", CustomerID: c}); err != nil {
		t.Fatal(err)
	}
	// true: esc 5, breaches 5. Seen as the app role: 3 of 5 (the 2 restricted issues are hidden): pinned undercount (QD-14).
	e, _ := r.svc.ExplainHealth(r.ctx, r.actor("viewer"), c.String())
	if got := string(e.Signals["open_escalations"].Value); got != "3" {
		t.Fatalf("open escalations %s, want 3 (true value 5)", got)
	}
}

func TestHealthRLSIsolatesWorkspaces(t *testing.T) {
	r, c := healthRig(t, "hrls")
	r.put(t, "admin", cfgIn(true))
	other := uid("hrls-other")
	r.owner(t, `ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY; INSERT INTO workspaces (id, slug, name, security_policy) VALUES ('`+other.String()+`', 'w-other', 'O', '{}'); ALTER TABLE workspaces FORCE ROW LEVEL SECURITY`)
	b, _ := json.Marshal(customers.HealthPayload{Mode: "workspace"})
	if err := (customers.HealthJob{DB: r.h}).Run(bg, jobs.Run{Workspace: other, Payload: b}); err != nil { // disabled there: stale, nothing
		t.Fatal(err)
	}
	if got := r.hstate(t, c); got != "-/-/false/false/r0" {
		t.Fatalf("another workspace's job scored this one: %s", got)
	}
}
