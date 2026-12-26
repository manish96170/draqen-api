//go:build dbtest

package article_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

// A failure write that fails must not stop the run: the others publish, the article is parked (settle failed, park works) or, when even that fails,
// is tried once in the run and reported at the end.
func TestDueJobFailingFailureWriteDoesNotStopTheRun(t *testing.T) {
	ws := uid("job-failwrite")
	r := newRig(t, ws)
	f := r.at(t0)
	c := r.cat(t, ws, "Cust", kb.AudienceCustomers, nil)
	bad := r.ready(t, ws, "Bad", kb.AudienceCustomers, &c)
	at := t0.Add(2 * time.Minute)
	if _, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: bad.ID, ExpectedVersion: bad.Version, PublishAt: &at}); err != nil {
		t.Fatal(err)
	}
	var good []uuid.UUID
	for _, n := range []string{"G1", "G2"} {
		good = append(good, r.scheduled(t, ws, n, t0.Add(3*time.Minute)).ID)
	}
	r.owner(t, ws, `UPDATE kb_categories SET audience = 'internal' WHERE id = '`+c.ID.String()+`'`)
	f.Set(t0.Add(4 * time.Minute))
	j := r.dueJobs(t, ws, r.withStore(t, r.auth, article.AllowAll{}, failStore{noEnd: map[uuid.UUID]bool{bad.ID: true}}))
	if err := runJob(j, r, ws); err != nil {
		t.Fatalf("parked article must not fail the run: %v", err)
	}
	for _, g := range good {
		if r.status(t, ws, g) != "published" {
			t.Fatal("the failing failure write starved another article")
		}
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND publish_attempts = 1 AND scheduled_publish_at > $2`, bad.ID, t0.Add(4*time.Minute)); n != 1 {
		t.Fatal("the article must be parked behind the claim")
	}
}

// Without the seen set a claim that keeps returning the same unparkable article would be tried again and again (and, with a batch of one, would
// never reach the others).
func TestDueJobSeenSetStopsAnUnparkableArticleAndServesTheRest(t *testing.T) {
	ws := uid("job-seen")
	r := newRig(t, ws)
	f := r.at(t0)
	bad := r.scheduled(t, ws, "Stuck", t0.Add(2*time.Minute))
	g := r.scheduled(t, ws, "Other", t0.Add(3*time.Minute))
	f.Set(t0.Add(4 * time.Minute))
	tried := map[uuid.UUID]int{}
	st := failStore{bad: map[uuid.UUID]bool{bad.ID: true}, noPark: map[uuid.UUID]bool{bad.ID: true}, tried: &tried}
	j := r.dueJobs(t, ws, r.withStore(t, r.auth, article.AllowAll{}, st))
	j.Batch = 1
	if err := runJob(j, r, ws); err == nil {
		t.Fatal("an unsettled article must be reported by the run")
	}
	if tried[bad.ID] != 1 || r.status(t, ws, g.ID) != "published" {
		t.Fatalf("tried %d times, other %s", tried[bad.ID], r.status(t, ws, g.ID))
	}
}

func TestDueJobFailurePayloadAndAudit(t *testing.T) {
	ws := uid("job-payload")
	r := newRig(t, ws)
	f := r.at(t0)
	a := r.scheduled(t, ws, "Payload", t0.Add(2*time.Minute))
	r.auth.DenyAtoms(article.AtomPublish)
	f.Set(t0.Add(5 * time.Minute))
	if err := runJob(r.dueJobs(t, ws, r.svc), r, ws); err != nil {
		t.Fatal(err)
	}
	var first, version string
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	if err := cn.QueryRow(bg, `SELECT envelope #>> '{payload,scheduled_for}', envelope #>> '{payload,version_id}' FROM outbox WHERE type = 'kb_article.publish_failed'`).Scan(&first, &version); err != nil {
		t.Fatal(err)
	}
	want, _ := time.Parse(time.RFC3339, first)
	if !want.Equal(t0.Add(2*time.Minute)) || version != a.DraftVersionID.String() {
		t.Fatalf("scheduled_for %s (the first due time, not the run time), version_id %s", first, version)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM audit_log WHERE action = 'kb_article.publish_failed' AND outcome = 'failure'`); n != 1 {
		t.Fatalf("the failure must be audited as failure (%d)", n)
	}
}

func TestDueJobRetryDoesNotBumpTheVersion(t *testing.T) {
	ws := uid("job-nobump")
	r := newRig(t, ws)
	f := r.at(t0)
	a := r.scheduled(t, ws, "Quiet", t0.Add(2*time.Minute))
	f.Set(t0.Add(3 * time.Minute))
	if err := runJob(r.dueJobs(t, ws, r.failing(t, a.ID)), r, ws); err != nil {
		t.Fatal(err)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND publish_attempts = 1 AND version = $2`, a.ID, a.Version); n != 1 {
		t.Fatal("a retry must not bump the version (an editor would get a 409)")
	}
}
