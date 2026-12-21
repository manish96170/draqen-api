//go:build dbtest

package customers_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// P1: unlink applies the project read decision: an actor without project.read gets the 404 of a project that is not linked, and removes nothing.
func TestUnlinkOfAnUnreadableProjectIsTheIdenticalNotFound(t *testing.T) {
	r, c := newNotesRig(t, "unlinkvis")
	p := r.project(t, "Alpha", "")
	if _, err := r.svc.LinkProject(r.ctx, r.actor("all"), customers.LinkInput{Ref: c.Slug(), ProjectID: p}); err != nil {
		t.Fatal(err)
	}
	e1 := r.svc.UnlinkProject(r.ctx, r.actor("noproj"), c.Slug(), p)
	e2 := r.svc.UnlinkProject(r.ctx, r.actor("noproj"), c.Slug(), r.project(t, "Beta", ""))
	if code(e1) != string(apperr.CodeNotFound) || problem(t, e1) != problem(t, e2) {
		t.Fatalf("unreadable vs not linked: %v / %v", e1, e2)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM customer_projects`); n != 1 {
		t.Errorf("%d links, the unreadable one was removed", n)
	}
}

// P2: the link limit is enforced at link time (422 project_link_limit), so a list never truncates silently.
func TestLinkLimitIsEnforcedAtLinkTime(t *testing.T) {
	r, c := newNotesRig(t, "linklimit")
	r.owner(t, `INSERT INTO projects (id, workspace_id, name, slug, status_id, sort_key) SELECT md5(':WS:' || 'lp' || g)::uuid, ':WS:', 'P' || g, 'lp-' || g, gen_random_uuid(), 'k' || g FROM generate_series(1, 500) g;
INSERT INTO customer_projects (workspace_id, customer_id, project_id) SELECT ':WS:', '`+c.ID().String()+`', id FROM projects`)
	_, err := r.svc.LinkProject(r.ctx, r.actor("all"), customers.LinkInput{Ref: c.Slug(), ProjectID: r.project(t, "Extra", "")})
	if code(err) != customers.CodeLinkLimit {
		t.Fatalf("want project_link_limit, got %v", err)
	}
	l, err := r.svc.ListProjects(r.ctx, r.actor("all"), c.Slug())
	if err != nil || len(l.Nodes) != customers.MaxLinkedProjects {
		t.Fatal(err, len(l.Nodes))
	}
}

// R4: links to soft-deleted projects (hidden from the list, not unlinkable) do not count toward the limit.
func TestSoftDeletedProjectsDoNotCountTowardTheLinkLimit(t *testing.T) {
	r, c := newNotesRig(t, "linkdel")
	r.owner(t, `INSERT INTO projects (id, workspace_id, name, slug, status_id, sort_key, deleted_at) SELECT md5(':WS:' || 'dp' || g)::uuid, ':WS:', 'D' || g, 'dp-' || g, gen_random_uuid(), 'k' || g, now() FROM generate_series(1, 500) g;
INSERT INTO customer_projects (workspace_id, customer_id, project_id) SELECT ':WS:', '`+c.ID().String()+`', id FROM projects`)
	if _, err := r.svc.LinkProject(r.ctx, r.actor("all"), customers.LinkInput{Ref: c.Slug(), ProjectID: r.project(t, "Live", "")}); err != nil {
		t.Fatalf("stale links to deleted projects blocked a new link: %v", err)
	}
}

// R5: at the limit, relinking an existing link is the documented 409, not the limit error.
func TestRelinkAtTheLimitIsAlreadyLinked(t *testing.T) {
	r, c := newNotesRig(t, "relink500")
	r.owner(t, `INSERT INTO projects (id, workspace_id, name, slug, status_id, sort_key) SELECT md5(':WS:' || 'rp' || g)::uuid, ':WS:', 'R' || g, 'rp-' || g, gen_random_uuid(), 'k' || g FROM generate_series(1, 500) g;
INSERT INTO customer_projects (workspace_id, customer_id, project_id) SELECT ':WS:', '`+c.ID().String()+`', id FROM projects`)
	existing := uid("none")
	r.owner(t, `SELECT 1`)
	l, err := r.svc.ListProjects(r.ctx, r.actor("all"), c.Slug())
	if err != nil || len(l.Nodes) == 0 {
		t.Fatal(err, len(l.Nodes))
	}
	existing = l.Nodes[0].ProjectID
	if _, err = r.svc.LinkProject(r.ctx, r.actor("all"), customers.LinkInput{Ref: c.Slug(), ProjectID: existing}); code(err) != customers.CodeProjectLinked {
		t.Fatalf("want project_already_linked, got %v", err)
	}
}
