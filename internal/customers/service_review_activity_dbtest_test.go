//go:build dbtest

package customers_test

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

func (r *rig) typed(t *testing.T, cust, typ, payload string) {
	t.Helper()
	r.owner(t, `INSERT INTO customer_events (id, workspace_id, customer_id, event_type, actor_type, payload) VALUES (gen_random_uuid(), ':WS:', '`+cust+`', '`+typ+`', 'user', '`+payload+`')`)
}

// P1-5: the feed gives the payload of a customer_request.* event only to an actor with customer_request.read; every actor gets the type, time and actor;
// financial keys are never returned. (The rows stand in for the outbox consumer, a separate unit, that writes the feed.)
func TestActivityProjectsPayloadsByEventFamily(t *testing.T) {
	r := newRig(t, "p15", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	id := c.ID().String()
	r.typed(t, id, "customer_request.created", `{"request":{"body":{"text":"secret ask"}},"demand_revenue":55}`)
	r.typed(t, id, "customer.updated", `{"changed":["name"],"customer":{"arr_cents":991,"currency":"USD","name":"x","contract_plan":"p"}}`)
	r.typed(t, id, "customer.note_added", `{"note":{"body":{"text":"note body"}}}`)
	get := func(tag string) map[string]string {
		p, err := r.svc.Activity(r.ctx, r.actor(tag), customers.ActivityQuery{Ref: c.Slug()})
		if err != nil || len(p.Nodes) != 3 {
			t.Fatalf("%s: %v %d", tag, err, len(p.Nodes))
		}
		out := map[string]string{}
		for _, n := range p.Nodes {
			out[n.Type] = string(n.Data)
		}
		return out
	}
	for tag, wantReq := range map[string]bool{"viewer": false, "reqreader": true} {
		got := get(tag)
		if has := strings.Contains(got["customer_request.created"], "secret ask"); has != wantReq {
			t.Errorf("%s: request payload visible=%v", tag, has)
		}
		if !strings.Contains(got["customer.note_added"], "note body") {
			t.Errorf("%s: note payload missing", tag)
		}
		for typ, d := range got {
			for _, leak := range []string{"991", "arr_cents", "currency", "contract_plan", "demand_revenue"} {
				if strings.Contains(d, leak) {
					t.Errorf("%s %s leaks %s: %s", tag, typ, leak, d)
				}
			}
		}
		if !strings.Contains(got["customer.updated"], "changed") {
			t.Errorf("%s: %s", tag, got["customer.updated"])
		}
	}
}
