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

func TestEventAudienceFollowsTheCategoryAudience(t *testing.T) {
	ws := wsID("evaud")
	r := newRig(t, ws)
	c1 := seedCustomer(t, r, ws, "acme")
	for _, aud := range []kb.Audience{kb.AudienceInternal, kb.AudienceCustomers, kb.AudiencePublic} {
		if _, err := r.svc.Create(r.ctx, actor(ws), category.CreateInput{Name: "Cat " + string(aud), Audience: aud}); err != nil {
			t.Fatal(err)
		}
	}
	ev := r.envelopes(t, ws, "kb_category.created")
	if len(ev) != 3 {
		t.Fatalf("%d events", len(ev))
	}
	if ev[0].Visibility != "internal" || len(ev[0].Audience.Customers) != 0 || !ev[0].Audience.Internal {
		t.Fatalf("internal category: %+v", ev[0])
	}
	for _, e := range ev[1:] {
		if e.Visibility != "customer" || !e.Audience.Internal || len(e.Audience.Customers) != 1 || e.Audience.Customers[0] != c1.String() {
			t.Fatalf("customer-readable category: %+v", e)
		}
	}
}

func TestAudienceChangeNotifiesCustomersWhoLoseAccess(t *testing.T) {
	ws := wsID("evlose")
	r := newRig(t, ws)
	c1 := seedCustomer(t, r, ws, "acme")
	c := r.create(t, ws, "Open", nil)
	in := kb.AudienceInternal
	if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: c.ID, ExpectedVersion: 1, Audience: &in}); err != nil {
		t.Fatal(err)
	}
	ev := r.envelopes(t, ws, "kb_category.updated")
	if len(ev) != 1 || len(ev[0].Audience.Customers) != 1 || ev[0].Audience.Customers[0] != c1.String() || ev[0].Visibility != "customer" {
		t.Fatalf("a customer that loses access must get the invalidation: %+v", ev)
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
