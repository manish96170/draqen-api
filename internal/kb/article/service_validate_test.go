package article

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func codes(err error) []string {
	var out []string
	if e, ok := err.(*apperr.Error); ok {
		for _, f := range e.Fields {
			out = append(out, f.Path+":"+f.Code)
		}
	}
	return out
}

func TestNormalizeTags(t *testing.T) {
	got, err := NormalizeTags([]string{" Billing ", "billing", "_Internal", "API"})
	if err != nil || strings.Join(got, ",") != "billing,_internal,api" {
		t.Fatalf("%v %v", got, err)
	}
	if _, err = NormalizeTags([]string{strings.Repeat("a", 41)}); len(codes(err)) != 1 {
		t.Fatalf("41 chars: %v", err)
	}
	if _, err = NormalizeTags([]string{strings.Repeat("a", 40)}); err != nil {
		t.Fatalf("40 chars: %v", err)
	}
	many := make([]string, 21)
	for i := range many {
		many[i] = "t" + strings.Repeat("x", i)
	}
	if _, err = NormalizeTags(many); err == nil {
		t.Fatal("21 tags accepted")
	}
	if _, err = NormalizeTags(many[:20]); err != nil {
		t.Fatalf("20 tags: %v", err)
	}
	if _, err = NormalizeTags([]string{" "}); err == nil {
		t.Fatal("empty tag accepted")
	}
}

func TestValidateCreateLimits(t *testing.T) {
	in, err := ValidateCreate(CreateInput{Title: "  Hello  "})
	if err != nil || in.Title != "Hello" || in.Audience != kb.AudienceInternal {
		t.Fatalf("defaults: %+v %v", in, err)
	}
	s := strings.Repeat("s", 301)
	for name, c := range map[string]CreateInput{
		"empty title": {Title: " "}, "long title": {Title: strings.Repeat("t", 201)}, "long summary": {Title: "x", Summary: &s},
		"bad audience": {Title: "x", Audience: "everyone"}, "bad slug": {Title: "x", Slug: "Bad_Slug"}, "long language": {Title: "x", Language: strings.Repeat("l", 36)},
	} {
		if _, err := ValidateCreate(c); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := ValidateCreate(CreateInput{Title: strings.Repeat("t", 200)}); err != nil {
		t.Fatalf("200 chars: %v", err)
	}
}

func TestValidateUpdateRequiresPositiveVersion(t *testing.T) {
	for _, v := range []int{0, -1} {
		if _, err := ValidateUpdate(UpdateInput{ExpectedVersion: v}); strings.Join(codes(err), ",") != "expected_version:required" {
			t.Errorf("version %d: %v", v, err)
		}
	}
	if _, err := ValidateUpdate(UpdateInput{ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateDelete(DeleteInput{}); err == nil {
		t.Fatal("delete without version")
	}
}

func TestAllowedMatrix(t *testing.T) {
	P, C, I := kb.AudiencePublic, kb.AudienceCustomers, kb.AudienceInternal
	for _, tc := range []struct {
		art, cat kb.Audience
		ok       bool
	}{{P, P, true}, {C, P, true}, {I, P, true}, {P, C, false}, {C, C, true}, {I, C, true}, {P, I, false}, {C, I, false}, {I, I, true}} {
		if Allowed(tc.art, tc.cat) != tc.ok {
			t.Errorf("article %s in category %s: want %v", tc.art, tc.cat, tc.ok)
		}
	}
	chain := []ChainNode{{Audience: P}, {Audience: C}}
	if effective(chain) != C || effective([]ChainNode{{Audience: P, Hidden: true}}) != I || effective(nil) != "" {
		t.Fatal("effective audience")
	}
	if checkPublishedPlacement(P, chain) == nil || checkPublishedPlacement(C, chain) != nil {
		t.Fatal("published placement")
	}
	if checkDraftPlacement(P, false, nil) == nil || checkDraftPlacement(I, false, nil) != nil || checkDraftPlacement(I, true, nil) == nil {
		t.Fatal("draft placement")
	}
}

func TestNormalizeBodyLimits(t *testing.T) {
	b, err := NormalizeBody(nil)
	if err != nil || string(b.JSON) != string(emptyBody.JSON) {
		t.Fatalf("empty: %s %v", b.JSON, err)
	}
	doc := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hello"}]}]}`)
	if b, err = NormalizeBody(doc); err != nil || b.Text != "hello" {
		t.Fatalf("doc: %+v %v", b, err)
	}
	if _, err = NormalizeBody(json.RawMessage(`{"type":"nope"}`)); err == nil {
		t.Fatal("bad doc accepted")
	}
	if _, err = NormalizeBody(json.RawMessage(strings.Repeat(" ", 10) + `{"a":"` + strings.Repeat("x", MaxBodyBytes) + `"}`)); len(codes(err)) != 1 {
		t.Fatalf("over 1 MB: %v", err)
	}
	img := `{"type":"image","attrs":{"file_id":"00000000-0000-0000-0000-000000000001"}}`
	n := func(k int) json.RawMessage {
		parts := make([]string, k)
		for i := range parts {
			parts[i] = img
		}
		return json.RawMessage(`{"type":"doc","content":[` + strings.Join(parts, ",") + `]}`)
	}
	if c := CountImages(n(31)); c != 31 {
		t.Fatalf("count %d", c)
	}
	if _, err = NormalizeBody(n(30)); err != nil {
		t.Fatalf("30 images: %v", err)
	}
	if _, err = NormalizeBody(n(31)); strings.Join(codes(err), ",") != "body_json:too_many_images" {
		t.Fatalf("31 images: %v", err)
	}
}

func TestCandidatesStartWithBase(t *testing.T) {
	c := candidates("how-to")
	if c[0] != "how-to" || c[1] != "how-to-2" || len(c) != MaxSuffix+1 {
		t.Fatalf("%v %d", c[:2], len(c))
	}
	if pathOf("", "a") != "a" || pathOf("x/y", "a") != "x/y/a" {
		t.Fatal("pathOf")
	}
}
