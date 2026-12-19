//go:build dbtest

package article_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

type envelope struct {
	Visibility string `json:"visibility"`
	Audience   struct {
		Internal  bool     `json:"internal"`
		Customers []string `json:"customer_ids"`
	} `json:"audience"`
	Payload struct {
		Before  bool           `json:"customer_visible_before"`
		After   bool           `json:"customer_visible_after"`
		Article map[string]any `json:"article"`
		Changed []string       `json:"changed"`
	} `json:"payload"`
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

func TestEventsAreStaffOnlyCarryTheActorAndHideInternalTitles(t *testing.T) {
	ws := uid("events")
	r := newRig(t, ws)
	cat := r.cat(t, ws, "Pub", kb.AudiencePublic, nil)
	r.create(t, ws, article.CreateInput{Title: "Secret plan"})
	a := r.create(t, ws, article.CreateInput{Title: "Open", Audience: kb.AudiencePublic, CategoryID: &cat.ID})
	ev := r.envelopes(t, ws, "kb_article.created")
	if len(ev) != 2 {
		t.Fatalf("created events %d", len(ev))
	}
	for i, e := range ev {
		if !e.Audience.Internal || len(e.Audience.Customers) != 0 || e.Visibility != "internal" || e.Actor.Type != "user" || e.Actor.ID != internal(ws).UserID.String() {
			t.Fatalf("event %d: %+v", i, e)
		}
	}
	if _, has := ev[0].Payload.Article["title"]; has {
		t.Fatalf("an internal article's title leaked into its event: %v", ev[0].Payload.Article)
	}
	r.publish(t, ws, a.ID)
	if _, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: 1, Audience: ptr(kb.AudienceInternal)}); err != nil {
		t.Fatal(err)
	}
	up := r.envelopes(t, ws, "kb_article.updated")
	if len(up) != 1 || !up[0].Payload.Before || up[0].Payload.After || up[0].Visibility != "customer" || len(up[0].Audience.Customers) != 0 {
		t.Fatalf("narrowing a published article must tell customers lost access without listing them: %+v", up)
	}
	if n := len(r.envelopes(t, ws, "kb_article.unpublished")); n != 1 {
		t.Fatalf("unpublished events %d", n)
	}
}

func TestOwnOnlyDecidesWhoMayEdit(t *testing.T) {
	ws := uid("ownonly")
	r := newRig(t, ws)
	a := r.create(t, ws, article.CreateInput{Title: "Mine"})
	r.auth.DenyAtoms(article.AtomAuthor, article.AtomPublish)
	if _, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: 1, Title: ptr("x")}); code(err) != "forbidden" {
		t.Fatalf("an editor without kb.author and kb.publish: %v", err)
	}
}
