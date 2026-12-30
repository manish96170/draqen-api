package article

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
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

func TestRestoreVersionAuthzAnd404s(t *testing.T) {
	ctx := context.Background()
	in := func(r *vrig, no int) RestoreVersionInput {
		return RestoreVersionInput{ID: r.art, VersionNo: no, ExpectedVersion: 1}
	}
	for name, c := range map[string]struct {
		atoms map[string]bool
		own   bool
		want  int
	}{
		"author who is not the owner": {map[string]bool{AtomAuthor: true}, false, 403},
		"publish only":                {map[string]bool{AtomPublish: true}, true, 403},
		"reviewer only":               {map[string]bool{AtomReview: true}, true, 403},
		"read only":                   {map[string]bool{AtomRead: true, AtomReadInternal: true}, true, 403},
	} {
		r := newVRig(t, c.atoms, 3)
		actor := r.other()
		if c.own {
			actor = r.owner
		}
		if _, err := r.svc.RestoreVersion(ctx, actor, in(r, 2)); statusOf(t, err) != c.want {
			t.Errorf("%s: %v, want %d", name, err, c.want)
		}
	}
	r := newVRig(t, map[string]bool{AtomAuthor: true}, 2)
	second := uuid.New()
	r.st.articles[[2]uuid.UUID{r.ws, second}] = liveArticle(second, nil)
	r.st.versions[[2]uuid.UUID{r.ws, second}] = []Version{{ID: uuid.New(), VersionNo: 7, Title: "x", Body: body()}}
	if _, err := r.svc.RestoreVersion(ctx, r.owner, in(r, 7)); statusOf(t, err) != 404 {
		t.Errorf("a number of another article: %v", err)
	}
	if _, err := r.svc.RestoreVersion(ctx, r.owner, RestoreVersionInput{ID: uuid.New(), VersionNo: 1, ExpectedVersion: 1}); statusOf(t, err) != 404 {
		t.Errorf("a missing article: %v", err)
	}
	foreign := reqctx.Actor{WorkspaceID: uuid.New(), UserID: r.owner.UserID, ActorID: r.owner.UserID, MemberType: "internal"}
	if _, err := r.svc.RestoreVersion(ctx, foreign, in(r, 1)); statusOf(t, err) != 404 {
		t.Errorf("another workspace: %v", err)
	}
}
