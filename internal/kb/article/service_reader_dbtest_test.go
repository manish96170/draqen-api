//go:build dbtest

package article_test

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// fixture builds one workspace with every hiding state. Names are the article titles.
type fixture struct {
	r     *rig
	ws    uuid.UUID
	other uuid.UUID
	t     *testing.T
}

func newFixture(t *testing.T, tag string) *fixture {
	t.Helper()
	ws, other := uid(tag), uid(tag+"/other")
	r := newRig(t, ws, other)
	f := &fixture{r: r, ws: ws, other: other, t: t}
	pub := r.cat(t, ws, "Pub", kb.AudiencePublic, nil)
	cust := r.cat(t, ws, "Cust", kb.AudienceCustomers, nil)
	in := r.cat(t, ws, "Int", kb.AudienceInternal, nil)
	pubUnderInt := r.cat(t, ws, "PubUnderInt", kb.AudiencePublic, &in.ID)
	arch := r.cat(t, ws, "Arch", kb.AudiencePublic, nil)
	del := r.cat(t, ws, "Del", kb.AudiencePublic, nil)
	f.live("pubA", pub.ID, kb.AudiencePublic)
	f.live("custA", cust.ID, kb.AudienceCustomers)
	f.live("wider", cust.ID, kb.AudiencePublic) // audience wider than its category: published directly, as a bad writer would leave it
	f.live("scopedA", pub.ID, kb.AudienceCustomers)
	f.live("tierA", pub.ID, kb.AudienceCustomers)
	f.live("intA", in.ID, kb.AudienceInternal)
	f.live("intInPub", pub.ID, kb.AudienceInternal)
	f.live("inIntChain", pubUnderInt.ID, kb.AudiencePublic)
	f.live("inArchCat", arch.ID, kb.AudiencePublic)
	f.live("inDelCat", del.ID, kb.AudiencePublic)
	f.live("deleted", pub.ID, kb.AudiencePublic)
	f.live("archived", pub.ID, kb.AudiencePublic)
	f.live("inReview", pub.ID, kb.AudiencePublic)
	r.create(t, ws, article.CreateInput{Title: "draft", Audience: kb.AudiencePublic, CategoryID: &pub.ID})
	r.create(t, ws, article.CreateInput{Title: "intNoCat"})
	r.owner(t, ws, fmt.Sprintf(`UPDATE kb_categories SET archived_at = now() WHERE id = '%s';
UPDATE kb_categories SET deleted_at = now() WHERE id = '%s';
UPDATE kb_articles SET status = 'archived', archived_at = now() WHERE title = 'archived';
UPDATE kb_articles SET status = 'in_review' WHERE title = 'inReview';
UPDATE kb_articles SET deleted_at = now() WHERE title = 'deleted';
INSERT INTO kb_audience_scopes (id, workspace_id, target_type, target_id, scope_type, scope_id)
  SELECT gen_random_uuid(), ':WS:', 'article', id, 'customer', '%s' FROM kb_articles WHERE title = 'scopedA';
INSERT INTO kb_audience_scopes (id, workspace_id, target_type, target_id, scope_type, scope_id)
  SELECT gen_random_uuid(), ':WS:', 'article', id, 'tier', '%s' FROM kb_articles WHERE title = 'tierA';`,
		arch.ID, del.ID, uid("c1/"+ws.String()), uid("t2/"+ws.String())))
	return f
}

func (f *fixture) live(title string, cat uuid.UUID, aud kb.Audience) {
	a := f.r.create(f.t, f.ws, article.CreateInput{Title: title, Audience: aud, CategoryID: &cat})
	f.r.publish(f.t, f.ws, a.ID)
}

var allTitles = []string{"pubA", "custA", "wider", "scopedA", "tierA", "intA", "intInPub", "inIntChain", "inArchCat", "inDelCat", "deleted", "archived", "inReview", "draft", "intNoCat"}

// guest is a guest member without a customer (a stub): it sees only unscoped content. The anonymous public-site reader has no actor; it
// is tested through the store with visibility.Anonymous (TestAnonymousViewerThroughTheStore).
func guest(ws uuid.UUID) reqctx.Actor {
	return reqctx.Actor{WorkspaceID: ws, UserID: uid("guest/" + ws.String()), MemberType: "guest", ActorType: "user"}
}

// titlesOf lists what the actor may read. An internal author lists through the service (listKbArticles needs an authoring atom); every other
// viewer (customer, guest, internal reader) cannot call the list (the service answers 403, see TestListIsForbiddenWithoutAnAuthoringAtom), so
// the reader predicate of the list statement is exercised through the store with the Viewer the service would derive.
func (f *fixture) titlesOf(t *testing.T, actor reqctx.Actor) []string {
	t.Helper()
	var out []string
	after := ""
	for {
		p, err := f.r.svc.List(f.r.ctx, actor, article.ListQuery{First: 3, After: after})
		if err != nil {
			return f.storeTitles(t, actor)
		}
		for _, n := range p.Nodes {
			out = append(out, n.Title)
		}
		if !p.HasNext {
			break
		}
		after = p.EndCursor
	}
	sort.Strings(out)
	return out
}

func (f *fixture) storeTitles(t *testing.T, actor reqctx.Actor) []string {
	t.Helper()
	v := visibility.FromActor(actor, nil, actor.MemberType == "internal", []string{"en"})
	if actor.CustomerID != uuid.Nil {
		tier := uid("t1/" + f.ws.String())
		if actor.CustomerID == uid("c3/"+f.ws.String()) {
			tier = uid("t2/" + f.ws.String())
		} else if actor.CustomerID == uid("c2/"+f.ws.String()) {
			tier = uuid.Nil
		}
		if tier != uuid.Nil {
			v.TierID = &tier
		}
	}
	var out []string
	err := f.r.h.WithTx(f.r.ctx, db.TxOptions{Workspace: actor.WorkspaceID, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		rows, _, err := article.PgStore{}.List(ctx, tx, actor.WorkspaceID, v, false, article.ListSpec{Order: article.Order{Name: "title", Expr: "a.title", Cast: "text"}, Limit: 200})
		for _, r := range rows {
			out = append(out, r.Title)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

func (f *fixture) getAll(t *testing.T, actor reqctx.Actor) []string {
	t.Helper()
	var out []string
	for _, title := range allTitles {
		id := f.r.ownerIDOf(t, f.ws, title)
		a, err := f.r.svc.Get(f.r.ctx, actor, article.GetQuery{ID: id})
		switch {
		case err == nil && a.Title == title:
			out = append(out, title)
		case err == nil:
			t.Fatalf("get %s returned %s", title, a.Title)
		case code(err) != "not_found":
			t.Fatalf("get %s: %v", title, err)
		}
	}
	sort.Strings(out)
	return out
}

func (r *rig) ownerIDOf(t *testing.T, ws uuid.UUID, title string) (id uuid.UUID) {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	if err := cn.QueryRow(bg, `SELECT id FROM kb_articles WHERE workspace_id = $1 AND title = $2`, ws, title).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func same(a, b []string) bool {
	x, y := append([]string{}, a...), append([]string{}, b...)
	sort.Strings(x)
	sort.Strings(y)
	return strings.Join(x, ",") == strings.Join(y, ",")
}

// A hidden article is not returned by get or by list for any viewer kind (the structural RULE-18 guard cannot prove it).
func TestHiddenArticlesAreNotReturnedByGetOrListForAnyViewerKind(t *testing.T) {
	f := newFixture(t, "matrix")
	f.r.auth.DenyAtoms(article.AtomAuthor, article.AtomReview, article.AtomPublish)
	cust := []string{"pubA", "custA"}
	internalReads := []string{"pubA", "custA", "wider", "scopedA", "tierA", "intA", "intInPub", "inIntChain", "inArchCat"}
	for name, tc := range map[string]struct {
		actor reqctx.Actor
		want  []string
	}{
		"guest no customer": {guest(f.ws), cust},
		"customer no scope": {customer(f.ws, 2), cust},
		"scoped customer":   {customer(f.ws, 1), append(append([]string{}, cust...), "scopedA")},
		"tier customer":     {customer(f.ws, 3), append(append([]string{}, cust...), "tierA")},
		"internal reader":   {internal(f.ws), internalReads},
	} {
		t.Run(name, func(t *testing.T) {
			if got := f.getAll(t, tc.actor); !same(got, tc.want) {
				t.Errorf("get returned %v, want %v", got, tc.want)
			}
			if got := f.titlesOf(t, tc.actor); !same(got, tc.want) {
				t.Errorf("list returned %v, want %v", got, tc.want)
			}
		})
	}
}
