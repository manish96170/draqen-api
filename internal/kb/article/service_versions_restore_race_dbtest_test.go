//go:build dbtest

package article_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

// noDuplicateNumbers is the backstop of the version number: UNIQUE (article_id, version_no) never fires, the writers queue on the row.
func noDuplicateNumbers(t *testing.T, l *lockRig, a article.Article, want int) {
	t.Helper()
	if n := l.r.count(t, l.ws, `SELECT count(*) FROM kb_article_versions WHERE article_id = $1`, a.ID); n != want {
		t.Fatalf("%d version rows, want %d", n, want)
	}
	if n := l.r.count(t, l.ws, `SELECT count(DISTINCT version_no) FROM kb_article_versions WHERE article_id = $1`, a.ID); n != want {
		t.Fatalf("duplicate version numbers, %d distinct of %d", n, want)
	}
}

func TestTwoRestoresWithTheSameExpectedVersionExactlyOneWins(t *testing.T) {
	l := newLockRig(t, "rv-race-two")
	r, ws := l.r, l.ws
	a := r.ready(t, ws, "A", kb.AudienceInternal, nil)
	r.addVersions(t, ws, a, 2, 3)
	restore := func(no int) func() error {
		return func() error {
			_, err := r.restoreV(internal(ws), a.ID, no, a.Version)
			return err
		}
	}
	exactlyOne(t, "two restores", l.race(t, a, restore(2), restore(3)))
	noDuplicateNumbers(t, l, a, 4)
	if n := r.count(t, ws, `SELECT count(*) FROM outbox WHERE type = 'kb_article.version_restored'`); n != 1 {
		t.Fatalf("%d restore events", n)
	}
}

func TestRestoreVersusUpdateExactlyOneWins(t *testing.T) {
	l := newLockRig(t, "rv-race-update")
	r, ws := l.r, l.ws
	a := r.ready(t, ws, "A", kb.AudienceInternal, nil)
	r.addVersions(t, ws, a, 2, 2)
	exactlyOne(t, "restore vs update", l.race(t, a,
		func() error { _, err := r.restoreV(internal(ws), a.ID, 2, a.Version); return err },
		func() error {
			_, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: a.Version, Body: doc("typed meanwhile")})
			return err
		}))
}

func TestRestoreVersusPublishLeavesOnePublishedAndNoLostDraft(t *testing.T) {
	l := newLockRig(t, "rv-race-publish")
	r, ws := l.r, l.ws
	a := r.ready(t, ws, "A", kb.AudienceInternal, nil)
	r.addVersions(t, ws, a, 2, 2)
	errs := l.race(t, a,
		func() error { _, err := r.restoreV(internal(ws), a.ID, 2, a.Version); return err },
		func() error {
			_, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version})
			return err
		})
	exactlyOne(t, "restore vs publish", errs)
	if n := r.count(t, ws, `SELECT count(*) FROM kb_article_versions WHERE article_id = $1 AND state = 'published'`, a.ID); n > 1 {
		t.Fatalf("%d published versions", n)
	}
	if errs[0] == nil {
		if n := r.count(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND status = 'draft' AND published_version_id IS NULL`, a.ID); n != 1 {
			t.Fatal("a restore must not publish")
		}
	}
}

// restoreVersus races a restore of version 2 against other, both with the version of the article as it is after setup: exactly one wins.
func restoreVersus(t *testing.T, tag string, publish bool, other func(r *rig, ws uuid.UUID, a article.Article) error) {
	t.Helper()
	l := newLockRig(t, tag)
	r, ws := l.r, l.ws
	r.at(t0)
	a := r.ready(t, ws, "A", kb.AudienceInternal, nil)
	if publish {
		a = r.pub(t, ws, a)
	}
	r.addVersions(t, ws, a, 2, 2)
	exactlyOne(t, tag, l.race(t, a,
		func() error { _, err := r.restoreV(internal(ws), a.ID, 2, a.Version); return err },
		func() error { return other(r, ws, a) }))
	noDuplicateNumbers(t, l, a, r.versionsOf(t, ws, a.ID))
}

func TestRestoreVersusScheduleExactlyOneWins(t *testing.T) {
	restoreVersus(t, "rv-race-schedule", false, func(r *rig, ws uuid.UUID, a article.Article) error {
		at := t0.Add(time.Hour)
		_, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version, PublishAt: &at})
		return err
	})
}

func TestRestoreVersusUnpublishExactlyOneWins(t *testing.T) {
	restoreVersus(t, "rv-race-unpublish", true, func(r *rig, ws uuid.UUID, a article.Article) error {
		_, err := r.svc.Unpublish(r.ctx, internal(ws), article.TransitionInput{ID: a.ID, ExpectedVersion: a.Version})
		return err
	})
}

func TestRestoreVersusDeleteLeavesNothingBehindADeletedArticle(t *testing.T) {
	l := newLockRig(t, "rv-race-delete")
	r, ws := l.r, l.ws
	a := r.ready(t, ws, "A", kb.AudienceInternal, nil)
	r.addVersions(t, ws, a, 2, 2)
	errs := l.race(t, a,
		func() error { _, err := r.restoreV(internal(ws), a.ID, 2, a.Version); return err },
		func() error {
			return r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: a.ID, ExpectedVersion: a.Version})
		})
	switch {
	case errs[0] == nil && code(errs[1]) == "conflict": // restore first: the delete saw a newer version
	case code(errs[0]) == "not_found" && errs[1] == nil: // delete first: the article is gone for the restore
	default:
		t.Fatalf("restore vs delete: %v", errs)
	}
	if _, err := r.restoreV(internal(ws), a.ID, 1, 99); code(err) != "not_found" && errs[1] == nil {
		t.Fatalf("a restore of a deleted article: %v", err)
	}
}
