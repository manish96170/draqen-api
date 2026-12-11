package issueviews_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/manish96170/draqen-api/internal/issueviews"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// A view that disappears (or moves team) between the authorization transaction and the write transaction must not be written to.
func TestWriteRevalidatesView(t *testing.T) {
	for name, tweak := range map[string]func(*memStore){
		"vanishes": func(m *memStore) { m.vanishAfterCheck = true },
		"retarget": func(m *memStore) { m.retargetAfterCheck = true },
	} {
		for _, c := range []struct{ method, body string }{{"PUT", `{"display":{"layout":"board"}}`}, {"DELETE", ""}} {
			t.Run(name+"/"+c.method, func(t *testing.T) {
				m := newMemStore(viewID)
				k := issueviews.Key{View: viewID}
				seeded := issueviews.State{SavedViewID: viewID, Display: json.RawMessage(`{"layout":"list"}`), CollapsedGroups: []string{}, Version: 1}
				s := newServer(t, &testkit.Authorizer{}, m)
				me := s.Member(t, s.Workspace("alpha", "active"), "internal")
				k.Workspace, k.User = me.Actor.WorkspaceID, me.Actor.UserID
				m.rows[k] = seeded
				tweak(m)
				var body any
				if c.body != "" {
					body = c.body
				}
				if r := s.Do(t, me, c.method, "/v1/views/"+viewID.String()+"/me-display", body); r.Status != http.StatusNotFound {
					t.Fatalf("%s status %d %s", c.method, r.Status, r.Body)
				}
				if got := m.rows[k]; got.Version != seeded.Version || string(got.Display) != string(seeded.Display) {
					t.Fatalf("row written despite 404: %+v", got)
				}
			})
		}
	}
}
