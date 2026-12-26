//go:build dbtest

package article_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// second is a second internal member of the workspace (a reviewer, or a publisher other than the author).
func (r *rig) second(t *testing.T, ws uuid.UUID) reqctx.Actor {
	t.Helper()
	u := uid("u2/" + ws.String())
	r.tdb.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+ws.String()+`', false);
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES ('`+u.String()+`', 'human', 'u2-`+ws.String()+`@example.test', 'u2', now()) ON CONFLICT DO NOTHING;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id, status, joined_at)
  VALUES (md5('`+ws.String()+`' || 'm2')::uuid, '`+ws.String()+`', '`+u.String()+`', 'internal', md5('`+ws.String()+`' || 'r')::uuid, 'active', now()) ON CONFLICT DO NOTHING;`)
	return reqctx.Actor{WorkspaceID: ws, UserID: u, ActorID: u, MemberType: "internal", ActorType: "user"}
}

// ready is an article with a body in a category of the audience, ready to publish.
func (r *rig) ready(t *testing.T, ws uuid.UUID, title string, aud kb.Audience, cat *kb.Category) article.Article {
	t.Helper()
	in := article.CreateInput{Title: title, Audience: aud, Body: doc("text of " + title)}
	if cat != nil {
		in.CategoryID = &cat.ID
	}
	return r.create(t, ws, in)
}

func (r *rig) pub(t *testing.T, ws uuid.UUID, a article.Article) article.Article {
	t.Helper()
	out, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	return out
}

// at runs later calls at the fake time.
func (r *rig) at(now time.Time) *clock.FakeClock {
	f := clock.Fake(now)
	r.ctx = clock.WithContext(r.ctx, f)
	return f
}

func (r *rig) count(t *testing.T, ws uuid.UUID, q string, args ...any) int {
	t.Helper()
	return r.ownerInt(t, ws, q, args...)
}
