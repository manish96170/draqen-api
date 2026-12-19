package article

import (
	"reflect"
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

// nonZero lists the exported fields of an Article (embedded kb.Article included) that are not the zero value.
func nonZero(a Article) []string {
	var out []string
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		for i := 0; i < v.NumField(); i++ {
			f := v.Type().Field(i)
			if f.Anonymous {
				walk(v.Field(i))
			} else if f.IsExported() && !v.Field(i).IsZero() {
				out = append(out, f.Name)
			}
		}
	}
	walk(reflect.ValueOf(a))
	return out
}

// P1-1: the exact set of fields per viewer kind.
func TestProjectExposesExactlyTheReaderFieldsToCustomersAndThePublic(t *testing.T) {
	cust := uuid.New()
	for name, v := range map[string]visibility.Viewer{
		"anonymous":                         visibility.Anonymous("en"),
		"customer":                          {MemberType: "customer", CustomerID: &cust},
		"guest":                             {MemberType: "guest"},
		"internal without kb.read.internal": {MemberType: "internal"},
	} {
		got := nonZero(Project(v, full()))
		want := slices.Clone(ReaderFields)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: fields %v, want exactly %v", name, got, want)
		}
		if tags := Project(v, full()).Tags; !slices.Equal(tags, []string{"a"}) {
			t.Errorf("%s: tags %v, internal labels must be stripped", name, tags)
		}
	}
}

func TestProjectKeepsTheHeadForAnInternalReaderButNeverTheDraft(t *testing.T) {
	v := visibility.Viewer{MemberType: "internal", CanReadInternal: true}
	a := Project(v, full())
	if a.Draft != nil || a.DraftVersionID != nil || a.ScheduledPublishAt != nil {
		t.Fatalf("an internal reader must not receive the draft or the schedule: %+v", a)
	}
	if a.OwnerID == nil || a.Version != 7 || !slices.Contains(a.Tags, "_internal") {
		t.Fatal("an internal reader keeps owner, version and internal tags")
	}
}
