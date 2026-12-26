//go:build dbtest

package article_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

// held runs the job while the row is held by a transaction that applies change, then releases it: the job's locked re-check sees the change.
func (l *lockRig) held(t *testing.T, a article.Article, change string) error {
	t.Helper()
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM kb_articles WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, l.ws, a.ID)
	if change != "" {
		l.exec(t, change)
	}
	done := make(chan error, 1)
	go func() { done <- runJob(l.r.dueJobs(t, l.ws, l.r.svc), l.r, l.ws) }()
	l.waitOn(t, "kb_articles", a.ID)
	l.exec(t, `COMMIT`)
	return finished(t, done, "job")
}

func dueRig(t *testing.T, tag string) (*lockRig, article.Article) {
	l := newLockRig(t, tag)
	f := l.r.at(t0)
	a := l.r.scheduled(t, l.ws, "Race", t0.Add(2*time.Minute))
	f.Set(t0.Add(3 * time.Minute))
	return l, a
}

func TestDueJobAgainstCancelUnpublishAndDelete(t *testing.T) {
	for name, c := range map[string]struct{ sql, want string }{
		"cancel": {`UPDATE kb_articles SET scheduled_publish_at = NULL, scheduled_by_id = NULL, version = version + 1 WHERE id = '%s'`, "draft"},
		"delete": {`UPDATE kb_articles SET deleted_at = now(), scheduled_publish_at = NULL, version = version + 1 WHERE id = '%s'`, "draft"},
		"later":  {`UPDATE kb_articles SET scheduled_publish_at = '2027-02-01', version = version + 1 WHERE id = '%s'`, "draft+scheduled"},
	} {
		t.Run(name, func(t *testing.T) {
			l, a := dueRig(t, "job-race-"+name)
			sql := fmt.Sprintf(c.sql, a.ID.String())
			if err := l.held(t, a, sql); err != nil || l.r.status(t, l.ws, a.ID) != c.want {
				t.Fatalf("%v %s", err, l.r.status(t, l.ws, a.ID))
			}
			if n := l.r.count(t, l.ws, `SELECT count(*) FROM outbox WHERE type IN ('kb_article.published', 'kb_article.publish_failed') AND envelope #>> '{payload,article_id}' = $1`, a.ID.String()); n != 0 {
				t.Fatal("a stale claim announced something")
			}
		})
	}
}

func TestDueJobAgainstAnEditPublishesTheEditedDraft(t *testing.T) {
	l, a := dueRig(t, "job-race-edit")
	sql := `UPDATE kb_article_versions SET body_text = 'raced edit' WHERE id = '` + a.DraftVersionID.String() + `'`
	if err := l.held(t, a, sql); err != nil || l.r.status(t, l.ws, a.ID) != "published" {
		t.Fatalf("%v", err)
	}
	if n := l.r.count(t, l.ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND body_text = 'raced edit'`, a.ID); n != 1 {
		t.Fatal("the job published a stale draft")
	}
}

func TestDueJobAgainstACategoryNarrowingFailsTheGate(t *testing.T) {
	l := newLockRig(t, "job-race-narrow")
	f := l.r.at(t0)
	c := l.r.cat(t, l.ws, "Cust", kb.AudienceCustomers, nil)
	a := l.r.ready(t, l.ws, "Wide", kb.AudienceCustomers, &c)
	at := t0.Add(2 * time.Minute)
	if _, err := l.r.svc.Publish(l.r.ctx, internal(l.ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version, PublishAt: &at}); err != nil {
		t.Fatal(err)
	}
	f.Set(t0.Add(3 * time.Minute))
	l.exec(t, `BEGIN`)
	l.exec(t, `UPDATE kb_categories SET audience = 'internal' WHERE workspace_id = $1 AND id = $2`, l.ws, c.ID)
	done := make(chan error, 1)
	go func() { done <- runJob(l.r.dueJobs(t, l.ws, l.r.svc), l.r, l.ws) }()
	time.Sleep(time.Second) // the job queues behind the narrowing (guard lock or category row)
	l.exec(t, `COMMIT`)
	if err := finished(t, done, "job"); err != nil {
		t.Fatal(err)
	}
	if got := l.r.failed(t, l.ws, a.ID); len(got) != 1 || got[0] != "audience_exceeds_category" || l.r.status(t, l.ws, a.ID) != "draft" {
		t.Fatalf("%v %s", got, l.r.status(t, l.ws, a.ID))
	}
}

func TestDueJobAgainstUnpublishOfAPublishedArticleWithANewerDraft(t *testing.T) {
	l := newLockRig(t, "job-race-unpub")
	f := l.r.at(t0)
	p := l.r.pub(t, l.ws, l.r.ready(t, l.ws, "Live", kb.AudienceInternal, nil))
	b, err := l.r.svc.Update(l.r.ctx, internal(l.ws), article.UpdateInput{ID: p.ID, ExpectedVersion: p.Version, Body: doc("newer")})
	if err != nil {
		t.Fatal(err)
	}
	at := t0.Add(2 * time.Minute)
	if _, err = l.r.svc.Publish(l.r.ctx, internal(l.ws), article.PublishInput{ID: p.ID, ExpectedVersion: b.Version, PublishAt: &at}); err != nil {
		t.Fatal(err)
	}
	f.Set(t0.Add(3 * time.Minute))
	err = l.held(t, p, `UPDATE kb_articles SET scheduled_publish_at = NULL, scheduled_by_id = NULL, status = 'draft', version = version + 1 WHERE id = '`+p.ID.String()+`'`)
	if err != nil || l.r.status(t, l.ws, p.ID) != "draft" || len(l.r.failed(t, l.ws, p.ID)) != 0 {
		t.Fatalf("%v %s", err, l.r.status(t, l.ws, p.ID))
	}
}
