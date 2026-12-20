//go:build dbtest

package article_test

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

func (r *rig) updatedEnvelopes(t *testing.T, ws interface{ String() string }, typ string) []string {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	rows, err := cn.Query(bg, `SELECT envelope::text FROM outbox WHERE type = $1 ORDER BY seq, created_at`, typ)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err = rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, strings.ToLower(s))
	}
	return out
}

// R2-P1-4: a combined audience change and rename never puts the NEW path of a newly hidden article into the envelope; the old path (the one
// that stops being readable) is named only because customers could read it before.
func TestPublicToInternalWithRenameNeverLeaksTheNewPath(t *testing.T) {
	ws := uid("transition")
	r := newRig(t, ws)
	cat := r.cat(t, ws, "Open", kb.AudiencePublic, nil)
	a := r.create(t, ws, article.CreateInput{Title: "Launch", Slug: "launch-old", Audience: kb.AudiencePublic, CategoryID: &cat.ID})
	r.publish(t, ws, a.ID)
	if _, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: 1, Audience: ptr(kb.AudienceInternal), Slug: ptr("secret-merger-plan")}); err != nil {
		t.Fatal(err)
	}
	for _, typ := range []string{"kb_article.updated", "kb_article.unpublished"} {
		for _, env := range r.updatedEnvelopes(t, ws, typ) {
			if strings.Contains(env, "secret-merger-plan") {
				t.Errorf("%s: the new slug or path of a newly hidden article is in the envelope: %s", typ, env)
			}
			if !strings.Contains(env, "open/launch-old") {
				t.Errorf("%s: the path that stops being readable is not named: %s", typ, env)
			}
		}
	}
}

// The reverse: internal to public with a rename. The new path appears (customers can read it after) and the old one never does (they could
// not read it before).
func TestInternalToPublicWithRenameIncludesOnlyTheNewPath(t *testing.T) {
	ws := uid("transition2")
	r := newRig(t, ws)
	cat := r.cat(t, ws, "Open", kb.AudiencePublic, nil)
	a := r.create(t, ws, article.CreateInput{Title: "Draft plan", Slug: "internal-codename", CategoryID: &cat.ID})
	r.publish(t, ws, a.ID)
	if _, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: 1, Audience: ptr(kb.AudiencePublic), Slug: ptr("public-name")}); err != nil {
		t.Fatal(err)
	}
	envs := r.updatedEnvelopes(t, ws, "kb_article.updated")
	if len(envs) != 1 {
		t.Fatalf("%d updated events", len(envs))
	}
	if !strings.Contains(envs[0], "open/public-name") || strings.Contains(envs[0], "internal-codename") {
		t.Fatalf("only the new path may appear: %s", envs[0])
	}
}
