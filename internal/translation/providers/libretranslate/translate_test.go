package libretranslate_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/libretranslate"
)

func TestTranslateBatchRequestShape(t *testing.T) {
	a, d := newRig(t, echoTranslate, func(c *libretranslate.Config) { c.APIKey = secret(fixtureAuth) })
	segs := []string{`Hello <x id="p1"/> world`, `<r id="r1">bold</r> text`}
	resp, err := a.Translate(t.Context(), providers.Request{Segments: segs, Target: "de-AT", Markup: providers.MarkupXML})
	if err != nil || resp.Errs != nil {
		t.Fatalf("err=%v errs=%v", err, resp.Errs)
	}
	if resp.Segments[0] != "[de] "+segs[0] || resp.Segments[1] != "[de] "+segs[1] {
		t.Fatalf("segments %q", resp.Segments)
	}
	if want := len([]rune(segs[0])) + len([]rune(segs[1])); resp.BilledChars != want {
		t.Fatalf("billed %d want %d", resp.BilledChars, want)
	}
	c := d.calls()[0]
	b := c.json(t)
	if c.Method != "POST" || c.Path != "/translate" || c.Query != "" {
		t.Fatalf("call %+v", c)
	}
	if b["source"] != "auto" || b["target"] != "de" || b["format"] != "html" || b["api_key"] != fixtureAuth {
		t.Fatalf("body %v", b)
	}
	if q := b["q"].([]any); len(q) != 2 || q[0] != segs[0] {
		t.Fatalf("q %v", q)
	}
	for _, u := range d.seen {
		if strings.Contains(u, "Hello") || strings.Contains(u, fixtureAuth) || strings.Contains(u, "?") {
			t.Fatalf("text or key in URL %q", u)
		}
	}
	if c.Header.Get("Authorization") != "" || c.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("headers %v", c.Header)
	}
}

func TestTranslatePlainFormatExplicitSourceNoKey(t *testing.T) {
	a, d := newRig(t, echoTranslate, nil)
	_, err := a.Translate(t.Context(), providers.Request{Segments: []string{"hi"}, Source: "pt-BR", Target: "zh-TW", Markup: providers.MarkupPlain})
	if err != nil {
		t.Fatal(err)
	}
	b := d.calls()[0].json(t)
	if b["format"] != "text" || b["source"] != "pt-BR" || b["target"] != "zh-Hant" {
		t.Fatalf("body %v", b)
	}
	if _, has := b["api_key"]; has {
		t.Fatal("api_key sent although none is configured")
	}
}

func TestTranslateBlankSegmentsSkipped(t *testing.T) {
	a, d := newRig(t, echoTranslate, nil)
	resp, err := a.Translate(t.Context(), providers.Request{Segments: []string{"", "a", "  "}, Target: "fr"})
	if err != nil || resp.Segments[0] != "" || resp.Segments[1] != "[fr] a" || resp.Segments[2] != "  " || resp.BilledChars != 1 {
		t.Fatalf("%+v %v", resp, err)
	}
	if q := d.calls()[0].json(t)["q"].([]any); len(q) != 1 {
		t.Fatalf("blank segments were sent: %v", q)
	}
	if _, err = a.Translate(t.Context(), providers.Request{Segments: []string{" "}, Target: "fr"}); err != nil || len(d.calls()) != 1 {
		t.Fatal("an all-blank batch must not call the server")
	}
}

func TestTranslateWrongCountIsBadResponse(t *testing.T) {
	for _, body := range []string{`{"translatedText":["only one"]}`, `{"translatedText":[]}`, `{"translatedText":["a","b","c"]}`, `{"translatedText":"a string"}`, `{}`} {
		a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, 200, body) }, nil)
		_, err := a.Translate(t.Context(), providers.Request{Segments: []string{"a", "b"}, Target: "fr"})
		if err == nil || !errors.Is(err, providers.ErrBadResponse) || providers.Classify(err) != providers.ClassTransient {
			t.Fatalf("%s: err=%v", body, err)
		}
	}
}

func TestTranslatePartialFailurePerSegment(t *testing.T) {
	a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) {
		reply(w, 200, `{"translatedText":["ok","",null],"detectedLanguage":[{"language":"en","confidence":90},{"language":"de","confidence":10},{"language":"fr","confidence":5}]}`)
	}, nil)
	resp, err := a.Translate(t.Context(), providers.Request{Segments: []string{"a", "b", "c"}, Target: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Errs == nil || resp.Errs[0] != nil || providers.Classify(resp.Errs[1]) != providers.ClassTransient || resp.Errs[2] == nil {
		t.Fatalf("errs %v", resp.Errs)
	}
	if resp.Segments[0] != "ok" || resp.BilledChars != 1 || resp.Detected[0] != "en" || resp.Detected[1] != "de" {
		t.Fatalf("%+v", resp)
	}
}

func TestTranslateLocalLimits(t *testing.T) {
	a, d := newRig(t, echoTranslate, func(c *libretranslate.Config) { c.MaxSegs, c.MaxChars = 2, 10 })
	for _, segs := range [][]string{{"a", "b", "c"}, {"123456", "123456"}} {
		_, err := a.Translate(t.Context(), providers.Request{Segments: segs, Target: "fr"})
		if providers.Classify(err) != providers.ClassTooLarge {
			t.Fatalf("%v: %v", segs, err)
		}
	}
	if len(d.calls()) != 0 {
		t.Fatal("an oversize batch reached the server")
	}
	if c := a.Caps(); c.MaxSegsPerReq != 2 || c.MaxCharsPerReq != 10 || !c.Detects || c.NativeGlossary || c.Markup != providers.MarkupXML || c.LocalOnly {
		t.Fatalf("caps %+v", c)
	}
}

func TestBadLanguageNoCall(t *testing.T) {
	a, d := newRig(t, echoTranslate, nil)
	for _, r := range []providers.Request{{Segments: []string{"a"}, Target: ""}, {Segments: []string{"a"}, Target: "fr", Source: "x!"}} {
		if _, err := a.Translate(t.Context(), r); providers.Classify(err) != providers.ClassBadLang {
			t.Fatalf("%v", err)
		}
	}
	if len(d.calls()) != 0 {
		t.Fatal("call made")
	}
}
