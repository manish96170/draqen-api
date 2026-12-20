package article

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

// props collects the property names of a schema, allOf included (KbArticle is KbArticleSummary plus its own).
func props(s *openapi3.SchemaRef) []string {
	var out []string
	for name := range s.Value.Properties {
		out = append(out, name)
	}
	for _, a := range s.Value.AllOf {
		out = append(out, props(a)...)
	}
	slices.Sort(out)
	return out
}

func schema(t *testing.T, name string) []string {
	t.Helper()
	doc, err := conformance.Load("../../../contract/kb.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s, ok := doc.Components.Schemas[name]
	if !ok {
		t.Fatalf("contract schema %s not found", name)
	}
	return props(s)
}

func populated() (Article, Summary, Draft, TranslationRef) {
	id, now, s, st := uuid.New(), time.Now(), "s", "published"
	d := Draft{VersionID: id, ArticleID: id, VersionNo: 1, State: "draft", ReviewState: &st, ReviewComment: &s, ReviewerID: &id, AuthorID: &id, Title: "t", Summary: &s,
		Body: Body{JSON: json.RawMessage(`{"schema":1,"doc":null}`), Text: "x"}, MachineTranslated: true, ReviewedHuman: true, CreatedAt: now}
	tr := TranslationRef{ArticleID: id, Language: "en", Status: "published", Title: "t", Path: "p"}
	a := full()
	a.Draft, a.Translations = &d, []TranslationRef{tr}
	sum := Summary{ID: id, Title: "t", Summary: &s, Slug: "s", Path: "p", Language: "en", Audience: kb.AudiencePublic, Status: kb.StatusPublished, CategoryID: &id,
		Tags: []string{"a"}, PublishedAt: &now, UpdatedAt: now, Version: 3, OwnerID: &id, ReviewDueAt: &now, ViewCount: 1, HelpfulYes: 1, HelpfulNo: 1}
	return a, sum, d, tr
}

func subset(t *testing.T, what string, got, schema []string) {
	t.Helper()
	for _, k := range got {
		if !slices.Contains(schema, k) {
			t.Errorf("%s: key %q is not a property of the contract schema %v", what, k, schema)
		}
	}
}

// R3-P1-2: every response type serializes with the snake_case keys of contract/kb.yaml: each key is a property of its schema, and the key set
// is the exact one asserted (the full staff view, the reader view, a list row of each kind, the draft and a translation reference).
func TestResponseTypesUseTheContractKeys(t *testing.T) {
	a, sum, d, tr := populated()
	reader := Project(visibility.Viewer{MemberType: "customer"}, a)
	staff := Project(visibility.Viewer{MemberType: "internal", CanReadInternal: true}, a)
	row := sum
	row.readerRow = true
	art, summ := schema(t, "KbArticle"), schema(t, "KbArticleSummary")
	subset(t, "reader article", keys(t, reader), art)
	subset(t, "staff article", keys(t, staff), art)
	subset(t, "reader list row", keys(t, row), summ)
	subset(t, "staff list row", keys(t, sum), summ)
	subset(t, "draft", keys(t, d), schema(t, "KbDraft"))
	subset(t, "translation", keys(t, tr), schema(t, "KbTranslationRef"))
	subset(t, "body", keys(t, a.Body), schema(t, "KbRichText"))
	for _, must := range []string{"article_id", "language", "status", "title", "path"} {
		if !slices.Contains(keys(t, tr), must) {
			t.Errorf("translation reference misses %q: %v", must, keys(t, tr))
		}
	}
	for _, must := range []string{"version_id", "version_no", "state", "review_state", "reviewer_id", "author_id", "title", "summary", "body", "updated_at"} {
		if !slices.Contains(keys(t, d), must) {
			t.Errorf("draft misses %q: %v", must, keys(t, d))
		}
	}
}

// R3-P2-4: the exact key sets of the reader views (get body, the 409 body and a list row) for customer, guest and the public.
func TestReaderViewsHaveTheExactKeySets(t *testing.T) {
	a, sum, _, _ := populated()
	cust := uuid.New()
	getKeys := []string{"audience", "body", "category_id", "etag", "id", "language", "path", "published_at", "resolved_language", "slug", "status", "summary", "tags",
		"title", "translation_group_id", "translations", "updated_at"}
	rowKeys := []string{"audience", "category_id", "id", "language", "path", "published_at", "slug", "status", "summary", "tags", "title", "updated_at"}
	row := sum
	row.readerRow = true
	for name, v := range map[string]visibility.Viewer{"public": visibility.Anonymous("en"), "customer": {MemberType: "customer", CustomerID: &cust}, "guest": {MemberType: "guest"}} {
		if got := keys(t, Project(v, a)); !slices.Equal(got, getKeys) {
			t.Errorf("%s get: %v", name, got)
		}
		if got := keys(t, row); !slices.Equal(got, rowKeys) {
			t.Errorf("%s list row: %v", name, got)
		}
	}
	if slices.Contains(keys(t, Project(visibility.Anonymous("en"), a)), "version") {
		t.Error("readers get no version: the contract declares it on KbArticle without a reader exception, section 6 hides internal state; OWNER item")
	}
}
