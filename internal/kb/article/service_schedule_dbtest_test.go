//go:build dbtest

package article_test

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

var t0 = time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC)

func TestScheduleWindowBoundaries(t *testing.T) {
	ws := uid("sch-range")
	r := newRig(t, ws)
	r.at(t0)
	a := r.ready(t, ws, "S", kb.AudienceInternal, nil)
	for name, c := range map[string]struct {
		at   time.Time
		want string
	}{
		"now":           {t0, article.CodeScheduleRange},
		"exactly 1 min": {t0.Add(time.Minute), article.CodeScheduleRange},
		"1 min 1 s":     {t0.Add(time.Minute + time.Second), ""},
		"365 d":         {t0.Add(365 * 24 * time.Hour), ""},
		"365 d 1 s":     {t0.Add(365*24*time.Hour + time.Second), article.CodeScheduleRange},
		"past":          {t0.Add(-time.Hour), article.CodeScheduleRange},
		"offset zone":   {t0.Add(2 * time.Hour).In(time.FixedZone("x", 5*3600+1800)), ""},
	} {
		at := c.at
		out, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version, PublishAt: &at})
		if code(err) != c.want && !(c.want == "" && err == nil) {
			t.Errorf("%s: got %v want %q", name, err, c.want)
			continue
		}
		if err == nil {
			a = out
			if out.ScheduledPublishAt == nil || !out.ScheduledPublishAt.Equal(at) {
				t.Errorf("%s: schedule %v", name, out.ScheduledPublishAt)
			}
		}
	}
}

func TestScheduleKeepsTheStatusRecordsWhoAndReplaces(t *testing.T) {
	ws := uid("sch-who")
	r := newRig(t, ws)
	r.at(t0)
	a := r.ready(t, ws, "S", kb.AudienceInternal, nil)
	one, two := t0.Add(time.Hour), t0.Add(2*time.Hour)
	s, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version, PublishAt: &one})
	if err != nil || s.Status != kb.StatusDraft || s.Draft == nil {
		t.Fatalf("%v %+v", err, s)
	}
	s, err = r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: s.Version, PublishAt: &two})
	if err != nil || !s.ScheduledPublishAt.Equal(two) {
		t.Fatalf("reschedule: %v %v", err, s.ScheduledPublishAt)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND scheduled_by_id = $2 AND publish_attempts = 0`, a.ID, internal(ws).UserID); n != 1 {
		t.Fatal("scheduled_by_id is not the scheduler")
	}
	if n := r.count(t, ws, `SELECT count(*) FROM outbox WHERE type = 'kb_article.publish_scheduled'`); n != 2 {
		t.Fatalf("%d publish_scheduled events", n)
	}
}

func TestScheduleRunsTheGatesNow(t *testing.T) {
	ws := uid("sch-gate")
	r := newRig(t, ws)
	r.at(t0)
	a := r.create(t, ws, article.CreateInput{Title: "No body"})
	at := t0.Add(time.Hour)
	if _, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version, PublishAt: &at}); code(err) != "gate_failed" {
		t.Fatalf("%v", err)
	}
}

func TestCancelScheduleIsIdempotent(t *testing.T) {
	ws := uid("sch-cancel")
	r := newRig(t, ws)
	r.at(t0)
	a := r.ready(t, ws, "S", kb.AudienceInternal, nil)
	at := t0.Add(time.Hour)
	s, _ := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version, PublishAt: &at})
	c, err := r.svc.CancelSchedule(r.ctx, internal(ws), article.CancelScheduleInput{ID: a.ID})
	if err != nil || c.ScheduledPublishAt != nil || c.Version != s.Version+1 {
		t.Fatalf("%v %+v", err, c)
	}
	again, err := r.svc.CancelSchedule(r.ctx, internal(ws), article.CancelScheduleInput{ID: a.ID})
	if err != nil || again.Version != c.Version {
		t.Fatalf("second cancel writes nothing: %v %d", err, again.Version)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND scheduled_by_id IS NULL AND publish_first_due_at IS NULL`, a.ID); n != 1 {
		t.Fatal("the retry state is not cleared")
	}
}

func TestUnpublishDeleteAndArchiveDropTheSchedule(t *testing.T) {
	ws := uid("sch-drop")
	r := newRig(t, ws)
	r.at(t0)
	at := t0.Add(time.Hour)
	for name, drop := range map[string]func(a article.Article) error{
		"unpublish": func(a article.Article) error {
			_, err := r.svc.Unpublish(r.ctx, internal(ws), article.TransitionInput{ID: a.ID, ExpectedVersion: a.Version})
			return err
		},
		"archive": func(a article.Article) error {
			_, err := r.svc.Archive(r.ctx, internal(ws), article.TransitionInput{ID: a.ID, ExpectedVersion: a.Version})
			return err
		},
		"delete": func(a article.Article) error {
			return r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: a.ID, ExpectedVersion: a.Version})
		},
	} {
		p := r.pub(t, ws, r.ready(t, ws, name, kb.AudienceInternal, nil))
		b, _ := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: p.ID, ExpectedVersion: p.Version, Body: doc("v2 " + name)})
		s, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: p.ID, ExpectedVersion: b.Version, PublishAt: &at})
		if err != nil || s.ScheduledPublishAt == nil {
			t.Fatalf("%s: schedule on a published article schedules its next draft: %v", name, err)
		}
		if err = drop(s); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if n := r.count(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND scheduled_publish_at IS NULL AND scheduled_by_id IS NULL`, p.ID); n != 1 {
			t.Errorf("%s left a schedule behind", name)
		}
	}
}

func TestScheduledArticleStaysEditableAndTheEditPublishes(t *testing.T) {
	ws := uid("sch-edit")
	r := newRig(t, ws)
	r.at(t0)
	a := r.ready(t, ws, "S", kb.AudienceInternal, nil)
	at := t0.Add(time.Hour)
	s, _ := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version, PublishAt: &at})
	e, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: s.Version, Body: doc("latest")})
	if err != nil || e.ScheduledPublishAt == nil {
		t.Fatalf("%v %+v", err, e)
	}
	p := r.pub(t, ws, e)
	if p.Body.Text != "latest" || p.ScheduledPublishAt != nil {
		t.Fatalf("publish takes the latest draft and clears the schedule: %+v", p)
	}
}
