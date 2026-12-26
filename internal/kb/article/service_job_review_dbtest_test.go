//go:build dbtest

package article_test

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

func TestReviewDueAnnouncesOncePerDueDateAndChangesNothing(t *testing.T) {
	ws := uid("job-review")
	r := newRig(t, ws)
	f := r.at(t0)
	due := r.pub(t, ws, r.ready(t, ws, "Due", kb.AudienceInternal, nil))
	r.pub(t, ws, r.ready(t, ws, "Fresh", kb.AudienceInternal, nil))
	old := r.pub(t, ws, r.ready(t, ws, "Ancient", kb.AudienceInternal, nil))
	r.owner(t, ws, `UPDATE kb_articles SET owner_id = created_by_id, review_due_at = '`+t0.Add(-time.Hour).Format(time.RFC3339)+`' WHERE id = '`+due.ID.String()+`';
UPDATE kb_articles SET owner_id = created_by_id, review_due_at = '`+t0.Add(-30*24*time.Hour).Format(time.RFC3339)+`' WHERE id = '`+old.ID.String()+`'`)
	j := r.dueJobs(t, ws, r.svc)
	j.ReviewPage = 1
	for i := 0; i < 2; i++ {
		if err := j.ReviewDue(r.ctx, jobs.Run{Workspace: ws}); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
	}
	if got := r.events(t, ws)["kb_article.review_due"]; got != 1 {
		t.Fatalf("announced %d times, want once (rerun, window)", got)
	}
	if r.status(t, ws, due.ID) != "published" {
		t.Fatal("review_due changes no status")
	}
	next := t0.Add(24 * time.Hour)
	r.owner(t, ws, `UPDATE kb_articles SET review_due_at = '`+next.Format(time.RFC3339)+`' WHERE id = '`+due.ID.String()+`'`)
	f.Set(next.Add(time.Minute))
	if err := j.ReviewDue(r.ctx, jobs.Run{Workspace: ws}); err != nil || r.events(t, ws)["kb_article.review_due"] != 2 {
		t.Fatalf("a new due date announces again: %v %v", err, r.events(t, ws))
	}
}

func TestReviewDueSkipsAnArticleWithoutOwner(t *testing.T) {
	ws := uid("job-review-owner")
	r := newRig(t, ws)
	r.at(t0)
	a := r.pub(t, ws, r.ready(t, ws, "NoOwner", kb.AudienceInternal, nil))
	r.owner(t, ws, `UPDATE kb_articles SET owner_id = NULL, review_due_at = '`+t0.Add(-time.Hour).Format(time.RFC3339)+`' WHERE id = '`+a.ID.String()+`'`)
	if err := r.dueJobs(t, ws, r.svc).ReviewDue(r.ctx, jobs.Run{Workspace: ws}); err != nil || r.events(t, ws)["kb_article.review_due"] != 0 {
		t.Fatalf("%v", err)
	}
}
