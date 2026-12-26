//go:build dbtest

package article_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/article"
)

// A reschedule between the failed settle and the park write wins: the park is conditional on the schedule it observed.
func TestDueJobParkDoesNotClobberAReschedule(t *testing.T) {
	ws := uid("job-park-resched")
	r := newRig(t, ws)
	f := r.at(t0)
	a := r.scheduled(t, ws, "Moved", t0.Add(2*time.Minute))
	f.Set(t0.Add(3 * time.Minute))
	later := t0.Add(48 * time.Hour)
	calls := 0
	st := failStore{bad: map[uuid.UUID]bool{a.ID: true}, calls: &calls}
	st.onPark = func(n int) error {
		if n == 1 { // the retry write inside settle fails: the transaction rolls back, then the park runs
			return errors.New("simulated failure of the retry write")
		}
		r.owner(t, ws, `UPDATE kb_articles SET scheduled_publish_at = '`+later.Format(time.RFC3339)+`' WHERE id = '`+a.ID.String()+`'`)
		return nil
	}
	if err := runJob(r.dueJobs(t, ws, r.withStore(t, r.auth, article.AllowAll{}, st)), r, ws); err != nil {
		t.Fatal(err)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND scheduled_publish_at = $2 AND publish_attempts = 0`, a.ID, later); n != 1 {
		t.Fatal("the park overwrote a reschedule")
	}
}

// A settle that fails for good must not leave the article scheduled forever: after the last backoff the park unschedules it.
func TestDueJobParkEndsAnArticleThatCannotBeSettled(t *testing.T) {
	ws := uid("job-park-end")
	r := newRig(t, ws)
	f := r.at(t0)
	a := r.scheduled(t, ws, "Forever", t0.Add(2*time.Minute))
	r.owner(t, ws, `UPDATE kb_articles SET publish_attempts = 2 WHERE id = '`+a.ID.String()+`'`)
	f.Set(t0.Add(3 * time.Minute))
	st := failStore{bad: map[uuid.UUID]bool{a.ID: true}, noEnd: map[uuid.UUID]bool{a.ID: true}}
	if err := runJob(r.dueJobs(t, ws, r.withStore(t, r.auth, article.AllowAll{}, st)), r, ws); err != nil {
		t.Fatal(err)
	}
	if r.status(t, ws, a.ID) != "draft" {
		t.Fatalf("still scheduled: %s", r.status(t, ws, a.ID))
	}
}
