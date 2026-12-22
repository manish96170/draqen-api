//go:build dbtest

package customers_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
)

func TestMentionsOfNonStaffAreRefused(t *testing.T) {
	r, c := newNotesRig(t, "nment")
	if _, err := r.svc.CreateNote(r.ctx, r.actor("all"), customers.NoteCreate{Ref: c.Slug(), Body: doc("hi", r.user("all2"))}); err != nil {
		t.Fatalf("staff mention: %v", err)
	}
	cm := r.user("custmem")
	r.owner(t, `ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES ('`+cm.String()+`', 'human', 'cm-:WS:@example.test', 'c', now());
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key, is_protected) VALUES (md5(':WS:' || 'rc')::uuid, ':WS:', 'customer_user', 'Cust', 'customer', 'b', false);
INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id, status, joined_at)
  VALUES (gen_random_uuid(), ':WS:', '`+cm.String()+`', 'customer', md5(':WS:' || 'rc')::uuid, 'active', now())`)
	for name, id := range map[string]uuid.UUID{"customer user": cm, "stranger": uuid.New()} {
		_, err := r.svc.CreateNote(r.ctx, r.actor("all"), customers.NoteCreate{Ref: c.Slug(), Body: doc("hi", id)})
		if code(err) != customers.CodeMentionNotStaff {
			t.Errorf("%s create: %v", name, err)
		}
		own := r.note(t, "all", c.Slug(), "base", false)
		_, err = r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: c.Slug(), NoteID: own.ID, Body: doc("hi", id)})
		if code(err) != customers.CodeMentionNotStaff {
			t.Errorf("%s update: %v", name, err)
		}
	}
}

func TestNoteBodyIsSanitisedAndRequired(t *testing.T) {
	r, c := newNotesRig(t, "nbody")
	bad := []*customers.RichText{nil, {}, {JSON: json.RawMessage(`null`)}, {JSON: json.RawMessage(`{"schema":1,"doc":{"type":"doc","content":[{"type":"script"}]}}`)}}
	for i, b := range bad {
		if _, err := r.svc.CreateNote(r.ctx, r.actor("all"), customers.NoteCreate{Ref: c.Slug(), Body: b}); code(err) == "" || !isApp(err) {
			t.Errorf("body %d accepted: %v", i, err)
		}
	}
	n := r.note(t, "all", c.Slug(), "plain words", false)
	if n.Body.Text != "plain words" {
		t.Errorf("text %q derived from the document", n.Body.Text)
	}
	up, err := r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: c.Slug(), NoteID: n.ID, Body: doc("edited")})
	if err != nil || up.EditedAt == nil {
		t.Fatal(err, up)
	}
	same, err := r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: c.Slug(), NoteID: n.ID, Body: doc("edited")})
	if err != nil || same.EditedAt == nil || !same.EditedAt.Equal(*up.EditedAt) {
		t.Fatal("an identical body must not restamp edited_at", err)
	}
}

func TestNoteRoundTripsTheEnvelope(t *testing.T) {
	r, c := newNotesRig(t, "nenv")
	n := r.note(t, "all", c.Slug(), "round trip", false)
	var env struct {
		Schema json.Number           `json:"schema"`
		Doc    struct{ Type string } `json:"doc"`
	}
	if err := json.Unmarshal(n.Body.JSON, &env); err != nil || env.Schema != "1" || env.Doc.Type != "doc" {
		t.Fatalf("body.json %s is not the envelope: %v", n.Body.JSON, err)
	}
	page, err := r.svc.ListNotes(r.ctx, r.actor("all"), customers.NoteListQuery{Ref: c.Slug(), First: 10})
	if err != nil || len(page.Nodes) != 1 || string(page.Nodes[0].Body.JSON) != string(n.Body.JSON) {
		t.Fatalf("list body differs from create: %v %v", err, page)
	}
	if _, err = r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: c.Slug(), NoteID: n.ID, Body: &customers.RichText{JSON: n.Body.JSON}}); err != nil {
		t.Fatalf("a read body must be writable as it is: %v", err)
	}
}
