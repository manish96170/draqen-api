package deepl_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/deepl"
)

func TestTranslateRequestShapeXML(t *testing.T) {
	a, d := newRig(t, echoTranslate, nil)
	segs := []string{`Hello <x id="p1"/> world`, `<r id="r1">bold</r> text`}
	resp, err := a.Translate(t.Context(), providers.Request{Segments: segs, Source: "en-GB", Target: "pt", Markup: providers.MarkupXML, Formality: "more"})
	if err != nil || resp.Errs != nil || resp.Segments[0] != "[PT-BR] "+segs[0] {
		t.Fatalf("%+v %v", resp, err)
	}
	if want := len([]rune(segs[0])) + len([]rune(segs[1])); resp.BilledChars != want || resp.Detected[0] != "en" {
		t.Fatalf("billed %d detected %v", resp.BilledChars, resp.Detected)
	}
	c := d.calls()[0]
	b := c.json(t)
	if c.Method != "POST" || c.Path != "/v2/translate" || c.Query != "" {
		t.Fatalf("%+v", c)
	}
	if c.Header.Get("Authorization") != "DeepL-Auth-Key "+fixtureAuth || c.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("headers %v", c.Header)
	}
	want := map[string]any{"target_lang": "PT-BR", "source_lang": "EN", "tag_handling": "xml", "split_sentences": "nonewlines",
		"preserve_formatting": true, "formality": "prefer_more"}
	for k, v := range want {
		if b[k] != v {
			t.Errorf("%s = %v, want %v", k, b[k], v)
		}
	}
	if tags := b["ignore_tags"].([]any); len(tags) != 1 || tags[0] != "x" {
		t.Errorf("ignore_tags %v", tags)
	}
	if _, has := b["glossary_id"]; has {
		t.Error("glossary_id without a native glossary")
	}
	for _, u := range d.seen {
		if strings.Contains(u, "Hello") || strings.Contains(u, fixtureAuth) || strings.Contains(u, "?") {
			t.Fatalf("text or key in URL %q", u)
		}
	}
}

func TestTranslatePlainAndOptions(t *testing.T) {
	a, d := newRig(t, echoTranslate, nil)
	for _, r := range []providers.Request{
		{Segments: []string{"hi"}, Target: "de", Formality: "less"},
		{Segments: []string{"hi"}, Source: "en", Target: "de", NativeGlossaryID: "abc-123"},
	} {
		if _, err := a.Translate(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}
	b0, b1 := d.calls()[0].json(t), d.calls()[1].json(t)
	if _, has := b0["tag_handling"]; has || b0["formality"] != "prefer_less" || b0["source_lang"] != nil {
		t.Fatalf("plain/auto body %v", b0)
	}
	if b1["glossary_id"] != "abc-123" || b1["source_lang"] != "EN" {
		t.Fatalf("glossary body %v", b1)
	}
}

func TestTranslateRejectsBadOptionsWithoutCall(t *testing.T) {
	a, d := newRig(t, echoTranslate, nil)
	for _, r := range []providers.Request{
		{Segments: []string{"a"}, Target: "de", Formality: "polite"},
		{Segments: []string{"a"}, Target: "de", NativeGlossaryID: "abc"},                             // glossary needs a source
		{Segments: []string{"a"}, Source: "en", Target: "de", NativeGlossaryID: `x","target_lang":`}, // shape
	} {
		if _, err := a.Translate(t.Context(), r); providers.Classify(err) != providers.ClassUnsupported {
			t.Errorf("%+v: %v", r, err)
		}
	}
	if _, err := a.Translate(t.Context(), providers.Request{Segments: []string{"a"}, Target: "!"}); providers.Classify(err) != providers.ClassBadLang {
		t.Error("bad target accepted")
	}
	if len(d.calls()) != 0 {
		t.Fatal("call made")
	}
}

func TestTranslateBlankAndWrongCount(t *testing.T) {
	a, d := newRig(t, echoTranslate, nil)
	resp, err := a.Translate(t.Context(), providers.Request{Segments: []string{"", "a"}, Target: "fr"})
	if err != nil || resp.Segments[0] != "" || resp.Segments[1] != "[FR] a" || resp.BilledChars != 1 || len(d.calls()) != 1 {
		t.Fatalf("%+v %v", resp, err)
	}
	for _, body := range []string{`{"translations":[]}`, `{"translations":[{"text":"x"},{"text":"y"},{"text":"z"}]}`, `{}`, `{"translations":{}}`} {
		b, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, 200, body) }, nil)
		_, err := b.Translate(t.Context(), providers.Request{Segments: []string{"a", "b"}, Target: "fr"})
		if !errors.Is(err, providers.ErrBadResponse) || providers.Classify(err) != providers.ClassTransient {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestTranslatePartialFailure(t *testing.T) {
	a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) {
		reply(w, 200, `{"translations":[{"detected_source_language":"EN","text":"ok"},{"text":""},{}]}`)
	}, nil)
	resp, err := a.Translate(t.Context(), providers.Request{Segments: []string{"a", "b", "c"}, Target: "fr"})
	if err != nil || resp.Errs[0] != nil || resp.Errs[1] == nil || resp.Errs[2] == nil || resp.BilledChars != 1 {
		t.Fatalf("%+v %v", resp, err)
	}
}

func TestLimitsAndCaps(t *testing.T) {
	a, d := newRig(t, echoTranslate, func(c *deepl.Config) { c.MaxSegs, c.MaxChars = 2, 10 })
	for _, segs := range [][]string{{"a", "b", "c"}, {"123456", "123456"}} {
		if _, err := a.Translate(t.Context(), providers.Request{Segments: segs, Target: "fr"}); providers.Classify(err) != providers.ClassTooLarge {
			t.Fatalf("%v", err)
		}
	}
	c := a.Caps()
	if len(d.calls()) != 0 || c.MaxSegsPerReq != 2 || c.MaxCharsPerReq != 10 || !c.NativeGlossary || c.Detects || c.LocalOnly || c.Markup != providers.MarkupXML {
		t.Fatalf("caps %+v", c)
	}
	def, _ := newRig(t, echoTranslate, nil)
	if c := def.Caps(); c.MaxSegsPerReq != 50 || c.MaxCharsPerReq != 30000 || def.Kind() != providers.KindDeepL {
		t.Fatalf("defaults %+v", c)
	}
}
