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

// P1-5 (M4): the feed shows a customer_request.* event, with its payload, type, actor and time, only to an actor with customer_request.read; financial keys are never returned. (The rows stand in for the outbox consumer, a separate unit, that writes the feed.)
func TestActivityProjectsPayloadsByEventFamily(t *testing.T) {
	r := newRig(t, "p15", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	id := c.ID().String()
	r.typed(t, id, "customer_request.created", `{"request":{"body":{"text":"secret ask"}},"demand_revenue":55}`)
	r.typed(t, id, "customer.updated", `{"changed":["name"],"customer":{"arr_cents":991,"currency":"USD","name":"x","contract_plan":"p"}}`)
	r.typed(t, id, "customer.note_added", `{"note":{"body":{"text":"note body"}}}`)
	get := func(tag string, want int) map[string]string {
		p, err := r.svc.Activity(r.ctx, r.actor(tag), customers.ActivityQuery{Ref: c.Slug()})
		if err != nil || len(p.Nodes) != want {
			t.Fatalf("%s: %v %d", tag, err, len(p.Nodes))
		}
		out := map[string]string{}
		for _, n := range p.Nodes {
			out[n.Type] = string(n.Data)
		}
		return out
	}
	for tag, wantReq := range map[string]bool{"viewer": false, "reqreader": true} {
		want := 2
		if wantReq {
			want = 3
		}
		got := get(tag, want)
		if _, has := got["customer_request.created"]; has != wantReq {
			t.Errorf("%s: request event visible=%v", tag, has)
		}
		if strings.Contains(got["customer_request.created"], "secret ask") && !wantReq {
			t.Errorf("%s: request payload visible", tag)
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
