//go:build dbtest

package customers_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

func TestHealthClearSurvivesALaterDisabledEdit(t *testing.T) {
	r, c := healthRig(t, "hclr")
	r.put(t, "admin", cfgIn(true)) // v1
	if err := r.runHealth(t, customers.HealthPayload{Mode: "workspace", ConfigVersion: 1}); err != nil {
		t.Fatal(err)
	}
	r.put(t, "admin", cfgIn(false)) // v2: queues the clear
	in := cfgIn(false)
	in.WindowDays = 30
	r.put(t, "admin", in) // v3 while disabled
	if err := r.runHealth(t, customers.HealthPayload{Mode: "clear", ConfigVersion: 2}); err != nil {
		t.Fatal(err)
	}
	if got := r.hstate(t, c); got != "-/-/false/false/r0" {
		t.Fatalf("the clear of v2 was cancelled by v3: %s", got)
	}
}

// P2-1: a soft-deleted breached issue does not count (RULE: live issues only).
func TestHealthBreachSignalIgnoresDeletedIssues(t *testing.T) {
	r, c := healthRig(t, "hdel")
	r.seedSLA(t)
	r.put(t, "admin", cfgIn(true))
	for i := 1; i <= 4; i++ {
		r.breachCust(t, i, c, "ok")
	}
	r.owner(t, `UPDATE issues SET deleted_at = now() WHERE id IN (md5(':WS:ci1')::uuid, md5(':WS:ci2')::uuid)`)
	if err := r.runHealth(t, customers.HealthPayload{Mode: "customer", CustomerID: c}); err != nil {
		t.Fatal(err)
	}
	e, _ := r.svc.ExplainHealth(r.ctx, r.actor("viewer"), c.String())
	if got := string(e.Signals["sla_breaches"].Value); got != "2" {
		t.Fatalf("sla_breaches %s, want 2 live", got)
	}
}

// P2-2: exact storage of a seven-decimal weight.
func TestHealthConfigStoresWeightsExactly(t *testing.T) {
	r, _ := healthRig(t, "hexact")
	in := cfgIn(false)
	in.Weights = nums("open_escalations", "0.3000001", "sla_breaches", "0.2999999", "csat", "2.5e-1", "ticket_volume_trend", "0.15")
	r.put(t, "admin", in)
	v, err := r.svc.GetHealthConfig(r.ctx, r.actor("viewer"))
	if err != nil || string(v.Weights.OpenEscalations) != "0.3000001" || string(v.Weights.SLABreaches) != "0.2999999" || string(v.Weights.CSAT) != "0.25" {
		t.Fatalf("%+v %v", v.Weights, err)
	}
}

// P1 (round 2): a customer scored, archived, then health disabled and re-enabled before the clear ran: the workspace recompute must clear it.
func TestHealthRecomputeClearsCustomersThatAreNoLongerScoreable(t *testing.T) {
	r, c := healthRig(t, "hunscore")
	arch := r.insertRaw(t, "Later", "")
	r.put(t, "admin", cfgIn(true)) // v1
	if err := r.runHealth(t, customers.HealthPayload{Mode: "workspace", ConfigVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if got := r.hstate(t, arch); got[0] == '-' {
		t.Fatalf("not scored: %s", got)
	}
	r.owner(t, `UPDATE customers SET status = 'archived' WHERE id = '`+arch.String()+`'`)
	r.put(t, "admin", cfgIn(false)) // v2: clear queued, not run
	r.put(t, "admin", cfgIn(true))  // v3
	if err := r.runHealth(t, customers.HealthPayload{Mode: "workspace", ConfigVersion: 3}); err != nil {
		t.Fatal(err)
	}
	if got := r.hstate(t, arch); got != "-/-/false/false/r0" {
		t.Fatalf("the archived customer kept its health: %s", got)
	}
	if got := r.hstate(t, c); got[0] == '-' {
		t.Fatalf("the active one lost its score: %s", got)
	}
	// restore: the next recompute scores it again
	r.owner(t, `UPDATE customers SET status = 'active' WHERE id = '`+arch.String()+`'`)
	if err := r.runHealth(t, customers.HealthPayload{Mode: "workspace", ConfigVersion: 3}); err != nil {
		t.Fatal(err)
	}
	if got := r.hstate(t, arch); got[0] == '-' {
		t.Fatalf("a restored customer is not scored: %s", got)
	}
}
