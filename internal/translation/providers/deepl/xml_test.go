package deepl_test

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/segment"
)

var tagRe = regexp.MustCompile(`<[^>]*>`)

// fakeDeepL translates "see" to "voir" in the text between tags only, keeping tags and entities as DeepL does with
// tag_handling=xml and ignore_tags=x.
func fakeDeepL(w http.ResponseWriter, _ *http.Request, c call) {
	var in struct {
		Text []string `json:"text"`
		Tag  string   `json:"tag_handling"`
	}
	_ = json.Unmarshal(c.Body, &in)
	out := make([]map[string]string, len(in.Text))
	for i, s := range in.Text {
		tags := tagRe.FindAllString(s, -1)
		parts := tagRe.Split(s, -1)
		var sb strings.Builder
		for j, p := range parts {
			sb.WriteString(strings.ReplaceAll(p, "see", "voir"))
			if j < len(tags) {
				sb.WriteString(tags[j])
			}
		}
		out[i] = map[string]string{"detected_source_language": "EN", "text": sb.String()}
	}
	reply(w, 200, map[string]any{"translations": out})
}

func TestXMLTagRoundTripValidates(t *testing.T) {
	a, d := newRig(t, fakeDeepL, nil)
	blk, err := segment.ExtractText("Please see https://example.test/a & see @bob <b>now</b> x < y", segment.Options{Mode: segment.XML})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(blk.Source, `<x id="p`) {
		t.Fatalf("no placeholders in %q", blk.Source)
	}
	resp, err := a.Translate(t.Context(), providers.Request{Segments: []string{blk.Source}, Source: "en", Target: "fr", Markup: providers.MarkupXML})
	if err != nil || resp.Errs != nil {
		t.Fatal(err, resp.Errs)
	}
	if !strings.Contains(resp.Segments[0], "voir") || !strings.Contains(resp.Segments[0], "&amp;") || !strings.Contains(resp.Segments[0], "&lt;") {
		t.Fatalf("translated %q", resp.Segments[0])
	}
	if err := segment.Validate(blk, segment.XML, resp.Segments[0]); err != nil {
		t.Fatalf("placeholders broke: %v: %q", err, resp.Segments[0])
	}
	if d.calls()[0].json(t)["tag_handling"] != "xml" {
		t.Fatal("tag_handling not sent")
	}
}
