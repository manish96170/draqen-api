//go:build dbtest

package article_test

import (
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

// race holds the article row, starts the given writers (all with the same expected version), waits until n of them queue and releases the row:
// the answers come back in the order of the callers.
func (l *lockRig) race(t *testing.T, a article.Article, writers ...func() error) []error {
	t.Helper()
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM kb_articles WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, l.ws, a.ID)
	errs := make([]error, len(writers))
	var wg sync.WaitGroup
	for i, w := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = w()
		}()
	}
	l.waitOn(t, "kb_articles", a.ID)
	l.waitForWaiters(t, len(writers))
	l.exec(t, `COMMIT`)
	wg.Wait()
	return errs
}

func exactlyOne(t *testing.T, what string, errs []error) {
	t.Helper()
	won := 0
	for _, e := range errs {
		switch {
		case e == nil:
			won++
		case code(e) == "conflict":
		default:
			t.Fatalf("%s: unexpected %v", what, e)
		}
	}
	if won != 1 {
		t.Fatalf("%s: %d writers won, want exactly 1 (%v)", what, won, errs)
	}
}

func TestDoublePublishExactlyOneWins(t *testing.T) {
	l := newLockRig(t, "race-double")
	r, ws := l.r, l.ws
	a := r.ready(t, ws, "D", kb.AudienceInternal, nil)
	pub := func() error {
		_, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version})
		return err
	}
	exactlyOne(t, "double publish", l.race(t, a, pub, pub))
	if n := r.count(t, ws, `SELECT count(*) FROM kb_article_versions WHERE article_id = $1 AND state = 'published'`, a.ID); n != 1 {
		t.Fatalf("%d published versions", n)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM outbox WHERE type = 'kb_article.published'`); n != 1 {
		t.Fatalf("%d published events", n)
	}
}

func TestPublishVersusAutosaveExactlyOneWins(t *testing.T) {
	l := newLockRig(t, "race-autosave")
	r, ws := l.r, l.ws
	a := r.ready(t, ws, "A", kb.AudienceInternal, nil)
	errs := l.race(t, a,
		func() error {
			_, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version})
			return err
		},
		func() error {
			_, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: a.Version, Body: doc("typed meanwhile")})
			return err
		})
	exactlyOne(t, "publish vs autosave", errs)
	var text string
	if err := l.owner.QueryRow(bg, `SELECT body_text FROM kb_articles WHERE id = $1`, a.ID).Scan(&text); err != nil {
		t.Fatal(err)
	}
	if errs[0] == nil && text != "text of A" || errs[1] == nil && text != "typed meanwhile" {
		t.Fatalf("head body after the race: %q (%v)", text, errs)
	}
}

func TestScheduleVersusUnpublishExactlyOneWins(t *testing.T) {
	l := newLockRig(t, "race-sched")
	r, ws := l.r, l.ws
	r.at(t0)
	p := r.pub(t, ws, r.ready(t, ws, "S", kb.AudienceInternal, nil))
	at := t0.Add(time.Hour)
	errs := l.race(t, p,
		func() error {
			_, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: p.ID, ExpectedVersion: p.Version, PublishAt: &at})
			return err
		},
		func() error {
			_, err := r.svc.Unpublish(r.ctx, internal(ws), article.TransitionInput{ID: p.ID, ExpectedVersion: p.Version})
			return err
		})
	// Publish of a published article without a newer draft is nothing_to_publish (422), not a conflict: the loser may be either error.
	if errs[1] != nil && code(errs[1]) != "conflict" {
		t.Fatalf("unpublish: %v", errs[1])
	}
	if errs[0] == nil && errs[1] == nil {
		t.Fatalf("both won: %v", errs)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND status = 'draft' AND scheduled_publish_at IS NOT NULL`, p.ID); n != 0 {
		t.Fatal("a draft article keeps a schedule that only a published one could have had")
	}
}

func TestPublishVersusCategoryMoveExactlyOneWins(t *testing.T) {
	l := newLockRig(t, "race-move")
	r, ws := l.r, l.ws
	open := r.cat(t, ws, "Open", kb.AudiencePublic, nil)
	closed := r.cat(t, ws, "Closed", kb.AudienceInternal, nil)
	a := r.ready(t, ws, "M", kb.AudienceInternal, &open)
	errs := l.race(t, a,
		func() error {
			_, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version})
			return err
		},
		func() error {
			_, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: a.Version, Category: article.Some(&closed.ID)})
			return err
		})
	exactlyOne(t, "publish vs move", errs)
}

// A category narrowing that holds the workspace guard lock makes the publish wait; after the commit the gate sees the narrowed category and
// answers gate_failed (RULE-4), in either order of the two writers.
