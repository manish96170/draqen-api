package article

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
)

func TestRestoreVersionNeedsAPositiveExpectedVersionAndNumber(t *testing.T) {
	r := newVRig(t, map[string]bool{AtomAuthor: true}, 3)
	for name, in := range map[string]RestoreVersionInput{
		"no expected_version":   {ID: r.art, VersionNo: 1},
		"negative expected":     {ID: r.art, VersionNo: 1, ExpectedVersion: -1},
		"version number zero":   {ID: r.art, VersionNo: 0, ExpectedVersion: 1},
		"version number negati": {ID: r.art, VersionNo: -4, ExpectedVersion: 1},
	} {
		_, err := r.svc.RestoreVersion(context.Background(), r.owner, in)
		if got := statusOf(t, err); got != 400 {
			t.Errorf("%s: status %d, want 400 validation_failed", name, got)
		}
	}
}

func TestRestoredBodyRunsTheDocumentRulesAgain(t *testing.T) {
	good := Version{Body: body(para("hello"))}
	if b, err := restoredBody(good); err != nil || b.Text != "hello" {
		t.Fatalf("a valid body: %+v %v", b, err)
	}
	if b, err := restoredBody(Version{}); err != nil || string(b.JSON) != string(emptyBody.JSON) {
		t.Fatalf("no body is the empty document: %+v %v", b, err)
	}
	old := Version{Body: &Body{JSON: json.RawMessage(`{"schema":1,"doc":{"type":"doc","content":[{"type":"gone_node"}]}}`)}}
	err := func() error { _, e := restoredBody(old); return e }()
	if code := statusOf(t, err); code != 422 {
		t.Fatalf("an old body that no longer validates: status %d (%v), want 422", code, err)
	}
}

func TestRestoreEventsAreTheCatalogueNamesOnly(t *testing.T) {
	id, vid := uuid.New(), uuid.New()
	var same Article
	same.ID, same.Status = id, kb.StatusDraft
	evs := restoreEvents(same, same, vid, 3)
	if len(evs) != 1 || evs[0].typ != "kb_article.version_restored" || !evs[0].internal || evs[0].audit != "restore_version" {
		t.Fatalf("a draft restore: %+v", evs)
	}
	if evs[0].extra["version_id"] != vid || evs[0].extra["restored_from"] != 3 || evs[0].extra["article_id"] != id {
		t.Errorf("payload: %v", evs[0].extra)
	}
	back := same
	back.Status = kb.StatusInReview
	evs = restoreEvents(back, same, vid, 3)
	if len(evs) != 2 || evs[1].typ != "kb_article.status_changed" || !evs[1].internal || evs[1].extra["from"] != "in_review" || evs[1].extra["to"] != "draft" {
		t.Fatalf("a restore from review: %+v", evs)
	}
}
