//go:build dbtest

package customers_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

type envelope struct {
	Visibility string `json:"visibility"`
	Audience   struct {
		Internal  bool     `json:"internal"`
		Customers []string `json:"customer_ids"`
		Users     []string `json:"shared_user_ids"`
	} `json:"audience"`
	Actor struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	} `json:"actor"`
	Payload map[string]json.RawMessage `json:"payload"`
	IK      string                     `json:"idempotency_key"`
}

func (r *rig) envelopes(t *testing.T, typ string) (out []envelope, raws []string) {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, r.ws.String()); err != nil {
		t.Fatal(err)
	}
	rows, err := cn.Query(bg, `SELECT envelope FROM outbox WHERE workspace_id = $1 AND type = $2 ORDER BY sync_id, seq`, r.ws, typ)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var e envelope
		if err = rows.Scan(&raw); err != nil || json.Unmarshal(raw, &e) != nil {
			t.Fatal(err)
		}
		out, raws = append(out, e), append(raws, string(raw))
	}
	return out, raws
}

// Events carry the AUTHENTICATED actor (not a system actor), are staff-only and enumerate no customer id, and never carry a financial value.
func TestCreateAndPatchEmitInternalEventsWithTheActor(t *testing.T) {
	r := newRig(t, "events", people)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme", ARRCents: ptr(int64(918273643)), Currency: ptr("USD"), ContractPlan: ptr("secretplan")})
	owner := r.user("sales")
	t2 := r.tier(2)
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), Owner: customers.Some(&owner), Tier: customers.Some(&t2),
		ARRCents: customers.Some(ptr(int64(918273644))), ContractPlan: customers.Some(ptr("newsecret"))}); err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"customer.created": 1, "customer.updated": 1, "customer.tier_changed": 1, "customer.owner_changed": 1, "customer.contract_updated": 1}
	for typ, n := range want {
		evs, raws := r.envelopes(t, typ)
		if len(evs) != n {
			t.Errorf("%s: %d events, want %d", typ, len(evs), n)
			continue
		}
		e := evs[0]
		if e.Visibility != "internal" || !e.Audience.Internal || len(e.Audience.Customers) != 0 || len(e.Audience.Users) != 0 {
			t.Errorf("%s: visibility %q audience %+v", typ, e.Visibility, e.Audience)
		}
		if e.Actor.ID != r.user("admin").String() || e.Actor.Type != "user" {
			t.Errorf("%s: actor %+v, want the authenticated user", typ, e.Actor)
		}
		for _, leak := range []string{"918273643", "918273644", "secretplan", "newsecret", "contract_plan\":", "arr_cents\":"} {
			if strings.Contains(raws[0], leak) {
				t.Errorf("%s: the envelope carries %q: %s", typ, leak, raws[0])
			}
		}
	}
	evs, _ := r.envelopes(t, "customer.updated")
	var changed []string
	_ = json.Unmarshal(evs[0].Payload["changed"], &changed)
	if len(changed) != 4 {
		t.Fatalf("changed %v", changed)
	}
}

func TestPatchThatChangesNothingEmitsNothing(t *testing.T) {
	r := newRig(t, "noevent", people)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), Name: ptr("Acme")}); err != nil {
		t.Fatal(err)
	}
	if evs, _ := r.envelopes(t, "customer.updated"); len(evs) != 0 {
		t.Fatalf("%d updated events for a no-op patch", len(evs))
	}
}
