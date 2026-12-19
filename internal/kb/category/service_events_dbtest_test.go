//go:build dbtest

package category_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/category"
)

type envelope struct {
	Visibility string `json:"visibility"`
	Audience   struct {
		Internal  bool     `json:"internal"`
		Customers []string `json:"customer_ids"`
	} `json:"audience"`
	Payload struct {
		Effective string `json:"effective_audience"`
		Before    bool   `json:"customer_visible_before"`
		After     bool   `json:"customer_visible_after"`
		Category  struct {
			ID      string `json:"id"`
			Version int    `json:"version"`
		} `json:"category"`
	} `json:"payload"`
	IK    string `json:"idempotency_key"`
	Actor struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	} `json:"actor"`
}

func (r *rig) envelopes(t *testing.T, ws uuid.UUID, typ string) (out []envelope) {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	rows, err := cn.Query(bg, `SELECT envelope FROM outbox WHERE workspace_id = $1 AND type = $2 ORDER BY seq, created_at`, ws, typ)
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
		out = append(out, e)
	}
	return out
}

func seedCustomer(t *testing.T, r *rig, ws uuid.UUID, tag string) uuid.UUID {
	t.Helper()
	id := uuid.NewSHA1(uuid.NameSpaceOID, []byte("cust"+tag))
	r.tdb.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+ws.String()+`', false);
INSERT INTO customers (id, workspace_id, name, slug) VALUES ('`+id.String()+`', '`+ws.String()+`', '`+tag+`', '`+tag+`');`)
	return id
}

func TestEventsStateTheEffectiveAudienceAndNeverListCustomers(t *testing.T) {
	ws := wsID("evaud")
	r := newRig(t, ws)
	r.customers(t, ws, 3)
	for _, aud := range []kb.Audience{kb.AudienceInternal, kb.AudienceCustomers, kb.AudiencePublic} {
		r.createAs(t, ws, "Cat "+string(aud), aud, nil)
	}
	ev := r.envelopes(t, ws, "kb_category.created")
	if len(ev) != 3 {
		t.Fatalf("%d events", len(ev))
	}
	for i, want := range []struct {
		eff string
		vis string
		cv  bool
	}{{"internal", "internal", false}, {"customers", "customer", true}, {"public", "customer", true}} {
		e := ev[i]
		if e.Payload.Effective != want.eff || e.Visibility != want.vis || e.Payload.After != want.cv || e.Payload.Before || !e.Audience.Internal || len(e.Audience.Customers) != 0 {
			t.Fatalf("event %d: %+v", i, e)
		}
	}
}

func TestAudienceChangeSaysCustomersLoseAccess(t *testing.T) {
	ws := wsID("evlose")
	r := newRig(t, ws)
	c := r.create(t, ws, "Open", nil)
	in := kb.AudienceInternal
	if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: c.ID, ExpectedVersion: 1, Audience: &in}); err != nil {
		t.Fatal(err)
	}
	ev := r.envelopes(t, ws, "kb_category.updated")
	if len(ev) != 1 || !ev[0].Payload.Before || ev[0].Payload.After || ev[0].Visibility != "customer" || ev[0].Payload.Effective != "internal" {
		t.Fatalf("customers that lose access must be told: %+v", ev)
	}
}

func TestEventsCarryTheAuthenticatedActor(t *testing.T) {
	ws := wsID("evactor")
	r := newRig(t, ws)
	a := actor(ws)
	r.create(t, ws, "Who", nil)
	ev := r.envelopes(t, ws, "kb_category.created")
	if len(ev) != 1 || ev[0].Actor.Type != "user" || ev[0].Actor.ID != a.UserID.String() {
		t.Fatalf("actor %+v, want user %s", ev[0].Actor, a.UserID)
	}
}

func TestLanguagesNeverCollide(t *testing.T) {
	ws := wsID("lang")
	r := newRig(t, ws)
	en := r.create(t, ws, "Guides", nil)
	de, err := r.svc.Create(r.ctx, actor(ws), category.CreateInput{Name: "Guides", Language: "de"})
	if err != nil || de.Path != "guides" || de.Language != "de" {
		t.Fatalf("same path in another language: %+v %v", de, err)
	}
	if _, err = r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: en.ID, ExpectedVersion: 1, Slug: ptr("docs")}); err != nil {
		t.Fatal(err)
	}
	if r.redirect(t, ws, "guides") != en.ID {
		t.Fatal("english redirect missing")
	}
	n := r.count(t, ws, `SELECT count(*) FROM kb_slug_redirects WHERE workspace_id = $1 AND language = 'de'`, ws)
	if n != 0 {
		t.Fatalf("a rename in en wrote %d redirects for de", n)
	}
	if got, _ := r.get(t, ws, de.ID); got != "guides" {
		t.Fatalf("de path changed to %q", got)
	}
}
