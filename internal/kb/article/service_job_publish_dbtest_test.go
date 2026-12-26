//go:build dbtest

package article_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

func TestDueJobPublishesTheLatestDraftOnceAndRerunIsHarmless(t *testing.T) {
	ws := uid("job-fire")
	r := newRig(t, ws)
	f := r.at(t0)
	a := r.scheduled(t, ws, "Soon", t0.Add(2*time.Minute))
	b, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: a.Version, Body: doc("edited after schedule")})
	if err != nil {
		t.Fatal(err)
	}
	j := r.dueJobs(t, ws, r.svc)
	if err = runJob(j, r, ws); err != nil || r.status(t, ws, a.ID) != "draft+scheduled" {
		t.Fatalf("not due yet: %v %s", err, r.status(t, ws, a.ID))
	}
	f.Set(t0.Add(121 * time.Second)) // a tick of up to 60 s plus the queue stays within 90 s of the due time
	before := r.events(t, ws)
	if err = runJob(j, r, ws); err != nil || r.status(t, ws, a.ID) != "published" {
		t.Fatalf("%v %s", err, r.status(t, ws, a.ID))
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND body_text = 'edited after schedule' AND scheduled_by_id IS NULL AND publish_attempts = 0`, a.ID); n != 1 {
		t.Fatalf("latest draft not published (v%d)", b.Version)
	}
	got := delta(before, r.events(t, ws))
	if len(got) != 2 || got[0] != "kb_article.published" || got[1] != "kb_article.status_changed:published" {
		t.Fatalf("events %v", got)
	}
	if err = runJob(j, r, ws); err != nil || len(delta(before, r.events(t, ws))) != 2 {
		t.Fatalf("rerun: %v", err)
	}
}

func TestDueJobStaleClaimsDoNothing(t *testing.T) {
	ws := uid("job-stale")
	r := newRig(t, ws)
	f := r.at(t0)
	un := r.scheduled(t, ws, "Cancelled", t0.Add(2*time.Minute))
	del := r.scheduled(t, ws, "Deleted", t0.Add(2*time.Minute))
	if _, err := r.svc.CancelSchedule(r.ctx, internal(ws), article.CancelScheduleInput{ID: un.ID}); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: del.ID, ExpectedVersion: del.Version}); err != nil {
		t.Fatal(err)
	}
	f.Set(t0.Add(time.Hour))
	before := r.events(t, ws)
	j := r.dueJobs(t, ws, r.svc)
	j.Claim = func(_ context.Context, _ int) ([]article.DueRef, error) {
		return []article.DueRef{{WS: ws, ID: un.ID}, {WS: ws, ID: del.ID}}, nil
	}
	if err := runJob(j, r, ws); err != nil || len(delta(before, r.events(t, ws))) != 0 || r.status(t, ws, un.ID) != "draft" {
		t.Fatalf("stale claims wrote: %v %v", err, delta(before, r.events(t, ws)))
	}
}

func TestDueJobTwoRunsAtOncePublishOnce(t *testing.T) {
	ws := uid("job-two")
	r := newRig(t, ws)
	f := r.at(t0)
	a := r.scheduled(t, ws, "Twice", t0.Add(2*time.Minute))
	f.Set(t0.Add(3 * time.Minute))
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = runJob(r.dueJobs(t, ws, r.svc), r, ws)
		}()
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || r.status(t, ws, a.ID) != "published" {
		t.Fatalf("%v %s", errs, r.status(t, ws, a.ID))
	}
	if n := r.count(t, ws, `SELECT count(*) FROM outbox WHERE type = 'kb_article.published' AND envelope #>> '{payload,article_id}' = $1`, a.ID.String()); n != 1 {
		t.Fatalf("published announced %d times", n)
	}
}

func TestDueJobStopsOnContextAndRenewsTheClaim(t *testing.T) {
	ws := uid("job-ctx")
	r := newRig(t, ws)
	f := r.at(t0)
	r.scheduled(t, ws, "A", t0.Add(2*time.Minute))
	r.scheduled(t, ws, "B", t0.Add(2*time.Minute))
	f.Set(t0.Add(3 * time.Minute))
	beats := 0
	j := r.dueJobs(t, ws, r.svc)
	if err := j.PublishDue(r.ctx, jobs.Run{Workspace: ws, Progress: func(int, int) { beats++ }}); err != nil || beats != 2 {
		t.Fatalf("%v beats %d", err, beats)
	}
	c := r.scheduled(t, ws, "C", t0.Add(5*time.Minute))
	f.Set(t0.Add(6 * time.Minute))
	ctx, cancel := context.WithCancel(r.ctx)
	cancel()
	if err := j.PublishDue(ctx, jobs.Run{Workspace: ws}); err == nil || r.status(t, ws, c.ID) != "draft+scheduled" {
		t.Fatalf("a cancelled run published: %v", err)
	}
}
