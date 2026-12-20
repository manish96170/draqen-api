package article

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/visibility"
)

func full() Article {
	id, now := uuid.New(), time.Now()
	a := Article{CategoryPath: "help", Path: "help/x", CreatedByID: &id, OwnerID: &id, ArchivedAt: &now, ReviewDueAt: &now, ScheduledPublishAt: &now,
		IsMachineTranslatedDraft: true, ViewCount: 9, HelpfulYes: 2, HelpfulNo: 1, ETag: "e", PublishedVersionID: &id, DraftVersionID: &id,
		Body: Body{JSON: []byte(`{}`), Text: "t"}, Draft: &Draft{Title: "d"}, ResolvedLanguage: "en", Translations: []TranslationRef{{Language: "de"}}}
	a.ID, a.WorkspaceID, a.CategoryID, a.TranslationGroupID = id, id, &id, id
	a.Language, a.Slug, a.Audience, a.Status, a.Title, a.Version, a.Tags = "en", "x", kb.AudiencePublic, kb.StatusPublished, "T", 7, []string{"a", "_internal"}
	a.PublishedAt, a.UpdatedAt, a.Summary = &now, now, &a.Slug
	return a
}

func keys(t *testing.T, v any) []string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err = json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// R2-P1-3: the SERIALIZED reader view has exactly the reader keys: nothing internal is present, not even as a zero value (no version, owner,
// counts, review dates, draft, workspace id), for the get body and for the body of a 409 (extensions.current).
func TestReaderJSONHasExactlyTheReaderKeys(t *testing.T) {
	cust := uuid.New()
	want := []string{"audience", "body", "category_id", "etag", "id", "language", "path", "published_at", "resolved_language", "slug", "status", "summary",
		"tags", "title", "translation_group_id", "translations", "updated_at"}
	for name, v := range map[string]visibility.Viewer{
		"anonymous": visibility.Anonymous("en"), "customer": {MemberType: "customer", CustomerID: &cust}, "guest": {MemberType: "guest"},
		"internal without kb.read.internal": {MemberType: "internal"},
	} {
		if got := keys(t, Project(v, full())); !slices.Equal(got, want) {
			t.Errorf("%s: keys %v, want exactly %v", name, got, want)
		}
		conflict := kb.VersionConflict(Project(v, full()))
		if got := keys(t, conflict.Extensions["current"]); !slices.Equal(got, want) {
			t.Errorf("%s: the 409 body has keys %v, want exactly %v", name, got, want)
		}
		if b, _ := json.Marshal(Project(v, full())); bytes.Contains(b, []byte("_internal")) {
			t.Errorf("%s: an internal tag was serialized", name)
		}
	}
}

func TestStaffJSONCarriesTheAuthoringKeysButNoDraftForAReader(t *testing.T) {
	v := visibility.Viewer{MemberType: "internal", CanReadInternal: true}
	got := keys(t, Project(v, full()))
	for _, must := range []string{"version", "owner_id", "view_count", "review_due_at"} {
		if !slices.Contains(got, must) {
			t.Errorf("an internal reader's view misses %q: %v", must, got)
		}
	}
	if slices.Contains(got, "draft") || slices.Contains(got, "scheduled_publish_at") {
		t.Errorf("draft or schedule in a reader view: %v", got)
	}
	if k := keys(t, Summary{Title: "x", readerRow: true}); slices.Contains(k, "version") || slices.Contains(k, "view_count") || slices.Contains(k, "workspace_id") {
		t.Errorf("a reader summary carries internal keys: %v", k)
	}
}

func TestProjectKeepsTheHeadForAnInternalReaderButNeverTheDraft(t *testing.T) {
	v := visibility.Viewer{MemberType: "internal", CanReadInternal: true}
	a := Project(v, full())
	if a.Draft != nil || a.DraftVersionID != nil || a.ScheduledPublishAt != nil {
		t.Fatalf("an internal reader must not receive the draft or the schedule: %+v", a)
	}
}
