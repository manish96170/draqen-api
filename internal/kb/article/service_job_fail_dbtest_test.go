//go:build dbtest

package article_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

// failed returns the reasons of the kb_article.publish_failed events of an article.
func (r *rig) failed(t *testing.T, ws, id uuid.UUID) (reasons []string) {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	rows, err := cn.Query(bg, `SELECT envelope #>> '{payload,reason}' FROM outbox WHERE type = 'kb_article.publish_failed' AND envelope #>> '{payload,article_id}' = $1`, id.String())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err = rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		reasons = append(reasons, s)
	}
	return reasons
}

func TestDueJobGateFailureStopsAtOnceAndClearsTheSchedule(t *testing.T) {
	ws := uid("job-gate")
	r := newRig(t, ws)
	f := r.at(t0)
	c := r.cat(t, ws, "Cust", kb.AudienceCustomers, nil)
	a := r.ready(t, ws, "Wide", kb.AudienceCustomers, &c)
	at := t0.Add(2 * time.Minute)
	s, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version, PublishAt: &at})
	if err != nil {
		t.Fatal(err)
	}
	r.owner(t, ws, `UPDATE kb_categories SET audience = 'internal' WHERE id = '`+c.ID.String()+`'`)
	f.Set(t0.Add(3 * time.Minute))
	j := r.dueJobs(t, ws, r.svc)
	for i := 0; i < 2; i++ { // the second run finds nothing to do
		if err = runJob(j, r, ws); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.failed(t, ws, s.ID); len(got) != 1 || got[0] != "audience_exceeds_category" {
		t.Fatalf("reasons %v", got)
	}
	if r.status(t, ws, s.ID) != "draft" {
		t.Fatal("the schedule must be cleared and the article stay a draft")
	}
}

func TestDueJobLostPermissionFailsClosed(t *testing.T) {
	ws := uid("job-perm")
	r := newRig(t, ws)
	f := r.at(t0)
	a := r.scheduled(t, ws, "Nobody", t0.Add(2*time.Minute))
	r.auth.DenyAtoms(article.AtomPublish)
	f.Set(t0.Add(3 * time.Minute))
	if err := runJob(r.dueJobs(t, ws, r.svc), r, ws); err != nil {
		t.Fatal(err)
	}
	if got := r.failed(t, ws, a.ID); len(got) != 1 || got[0] != article.ReasonPermissionLost || r.status(t, ws, a.ID) != "draft" {
		t.Fatalf("%v %s", got, r.status(t, ws, a.ID))
	}
}

func TestDueJobPoisonArticleRetriesThenFailsAndDoesNotBlockOthers(t *testing.T) {
	ws := uid("job-poison")
	r := newRig(t, ws)
	f := r.at(t0)
	bad := r.scheduled(t, ws, "Poison", t0.Add(2*time.Minute))
	var good []uuid.UUID
	for _, n := range []string{"G1", "G2", "G3"} {
		good = append(good, r.scheduled(t, ws, n, t0.Add(3*time.Minute)).ID)
	}
	j := r.dueJobs(t, ws, r.failing(t, bad.ID))
	f.Set(t0.Add(4 * time.Minute))
	if err := runJob(j, r, ws); err != nil {
		t.Fatal(err)
	}
	for _, g := range good {
		if r.status(t, ws, g) != "published" {
			t.Fatal("a failing article starved another one")
		}
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND publish_attempts = 1 AND scheduled_publish_at = $2`, bad.ID, t0.Add(5*time.Minute)); n != 1 {
		t.Fatal("first failure must push the schedule back by the first backoff")
	}
	f.Set(t0.Add(6 * time.Minute))
	if err := runJob(j, r, ws); err != nil || len(r.failed(t, ws, bad.ID)) != 0 {
		t.Fatalf("second attempt: %v", err)
	}
	f.Set(t0.Add(9 * time.Minute)) // attempts used up (two backoffs): the next failure ends it
	if err := runJob(j, r, ws); err != nil {
		t.Fatal(err)
	}
	if got := r.failed(t, ws, bad.ID); len(got) != 1 || got[0] != article.ReasonInternalError || r.status(t, ws, bad.ID) != "draft" {
		t.Fatalf("%v %s", got, r.status(t, ws, bad.ID))
	}
}

func TestDueJobPoisonWithinOneRunIsTriedOnce(t *testing.T) {
	ws := uid("job-excl")
	r := newRig(t, ws)
	f := r.at(t0)
	bad := r.scheduled(t, ws, "Poison", t0.Add(2*time.Minute))
	f.Set(t0.Add(3 * time.Minute))
	j := r.dueJobs(t, ws, r.failing(t, bad.ID))
	j.Batch = 1
	n := 0
	j.AfterArticle = func(int) error { n++; return nil }
	if err := runJob(j, r, ws); err != nil || n != 1 {
		t.Fatalf("%v tried %d times in one run", err, n)
	}
}
