//go:build dbtest

package customers_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

func TestHealthSignalsFromTheSourcesAndCrossingStagesTheEvent(t *testing.T) {
	r, c := healthRig(t, "hsig")
	r.seedSLA(t)
	r.put(t, "admin", cfgIn(true))
	chg := r.ownerInt(t, `SELECT count(*) FROM change_log WHERE workspace_id = $1 AND entity_id = $2`, r.ws, c)
	if err := r.runHealth(t, customers.HealthPayload{Mode: "customer", CustomerID: c}); err != nil {
		t.Fatal(err)
	}
	if got := r.hstate(t, c); !strings.HasPrefix(got, "100/good/") {
		t.Fatal(got)
	}
	// 5 open escalations (bad_at 5 -> 0), 10 breaches (bad_at 10 -> 0) among them: 5 issues, each also in issue_sla; csat missing; trend: 5 recent vs 0 prior -> 5/1 -> clamp 1 -> 0.
	for i := 1; i <= 5; i++ {
		r.breachCust(t, i, c, "breached")
	}
	r.owner(t, `UPDATE issues SET created_at = now() - interval '1 day'`)
	for i := 0; i < 5; i++ { // 5 more breaches on the same issues do not add (COUNT DISTINCT): still 5 of 10
		r.owner(t, fmt.Sprintf(`UPDATE issue_sla SET breached_at = now() WHERE id = md5(':WS:hs%d')::uuid`, i+1))
	}
	if err := r.runHealth(t, customers.HealthPayload{Mode: "customer", CustomerID: c}); err != nil {
		t.Fatal(err)
	}
	// esc 5 -> 0 (w .3), sla 5 -> .5 (w .3), trend 5/1 -> 0 (w .15); csat dropped: (.3*0 + .3*.5 + .15*0)/.75 = .2 -> 20 -> at_risk from good
	if got := r.hstate(t, c); got != "20/at_risk/true/true/r1" {
		t.Fatalf("%s", got)
	}
	evs, _ := r.envelopes(t, "customer.health_changed")
	if len(evs) != 1 || string(evs[0].Payload["score"]) != "20" || string(evs[0].Payload["previous"]) != "100" || string(evs[0].Payload["band"]) != `"at_risk"` {
		t.Fatalf("%+v", evs)
	}
	for _, k := range []string{"signals", "window_days", "missing"} {
		if _, ok := evs[0].Payload[k]; !ok {
			t.Errorf("payload lacks %s", k)
		}
	}
	// no RT, no AU in the catalogue: no change row and no audit row
	if n := r.ownerInt(t, `SELECT count(*) FROM change_log WHERE workspace_id = $1 AND entity_id = $2`, r.ws, c); n != chg {
		t.Errorf("%d change rows", n)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND action = 'customer.health_changed'`, r.ws); n != 0 {
		t.Errorf("%d audit rows", n)
	}
	if err := r.runHealth(t, customers.HealthPayload{Mode: "customer", CustomerID: c}); err != nil { // same data: same band, no second event
		t.Fatal(err)
	}
	if evs, _ = r.envelopes(t, "customer.health_changed"); len(evs) != 1 {
		t.Fatalf("%d events", len(evs))
	}
}

func (r *rig) seedSLA(t *testing.T) {
	r.owner(t, `INSERT INTO calendars (id, workspace_id, name, time_zone, is_24x7) VALUES (md5(':WS:cal')::uuid, ':WS:', 'c', 'UTC', true);
INSERT INTO sla_policies (id, workspace_id, name) VALUES (md5(':WS:pol')::uuid, ':WS:', 'p');
INSERT INTO sla_policy_versions (id, workspace_id, policy_id, version, created_by_id) VALUES (md5(':WS:pv')::uuid, ':WS:', md5(':WS:pol')::uuid, 1, '`+r.user("admin").String()+`')`)
}

func TestHealthRepeatedCrossingsGetDistinctKeys(t *testing.T) {
	r, c := healthRig(t, "hrev")
	r.put(t, "admin", cfgIn(true))
	flip := func(score int, band string) {
		r.owner(t, fmt.Sprintf(`UPDATE customers SET health_score = %d, health_band = '%s' WHERE id = '%s'`, score, band, c))
	}
	for i := 0; i < 3; i++ { // each run finds a stored band that differs from the computed good (score 100): a crossing every time
		flip(10, "at_risk")
		if err := r.runHealth(t, customers.HealthPayload{Mode: "customer", CustomerID: c}); err != nil {
			t.Fatal(err)
		}
	}
	if n := r.ownerInt(t, `SELECT count(DISTINCT idempotency_key) FROM outbox WHERE workspace_id = $1 AND type = 'customer.health_changed'`, r.ws); n != 3 {
		t.Fatalf("%d distinct keys", n)
	}
	if got := r.hstate(t, c); !strings.HasSuffix(got, "/r3") {
		t.Fatal(got)
	}
}
