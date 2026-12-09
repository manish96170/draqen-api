package google_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/google"
)

func req(markup providers.MarkupMode, segs ...string) providers.Request {
	return providers.Request{Segments: segs, Source: "en", Target: "de", Markup: markup}
}

func TestTranslatePlainRequestShape(t *testing.T) {
	a, d := newRig(t, echo, nil)
	res, err := a.Translate(t.Context(), req(providers.MarkupPlain, "one", "  ", "two"))
	if err != nil || res.Segments[0] != "[DE]one" || res.Segments[1] != "  " || res.Segments[2] != "[DE]two" || res.BilledChars != 6 {
		t.Fatalf("%+v %v", res, err)
	}
	c := d.seen()
	if len(c) != 1 || c[0].Path != "/v3/projects/proj-1/locations/global:translateText" || d.hosts[0] != "translation.googleapis.com" {
		t.Fatalf("calls %+v hosts %v", c, d.hosts)
	}
	if c[0].Header.Get("Authorization") != "Bearer "+fixtureToken {
		t.Fatal("bearer header missing")
	}
	m := c[0].json(t)
	if m["mimeType"] != "text/plain" || m["sourceLanguageCode"] != "en" || m["targetLanguageCode"] != "de" || len(m["contents"].([]any)) != 2 {
		t.Fatalf("%v", m)
	}
}

func TestTranslateXMLRoundTrip(t *testing.T) {
	a, d := newRig(t, echo, nil)
	in := `Ask <x id="p0"/> about <r id="r1">the <x id="g2"/> link</r> &amp; more`
	res, err := a.Translate(t.Context(), req(providers.MarkupXML, in))
	if err != nil || res.Segments[0] != "[DE]"+in {
		t.Fatalf("%+v %v", res, err)
	}
	m := d.seen()[0].json(t)
	body := m["contents"].([]any)[0].(string)
	if m["mimeType"] != "text/html" || !strings.Contains(body, `<span translate="no" id="p0"></span>`) ||
		!strings.Contains(body, `<span id="r1">`) || strings.Contains(body, `<x `) || strings.Contains(body, `</r>`) {
		t.Fatalf("placeholders not mapped to spans: %s", body)
	}
}

func TestTranslateXMLNestedForeignSpanKept(t *testing.T) {
	a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) {
		reply(w, 200, `{"translations":[{"translatedText":"<span class=\"q\">a <span translate=\"no\" id=\"p0\"></span></span><span id=\"r1\">b</span>"}]}`)
	}, nil)
	res, err := a.Translate(t.Context(), req(providers.MarkupXML, "x"))
	if want := `<span class="q">a <x id="p0"/></span><r id="r1">b</r>`; err != nil || res.Segments[0] != want {
		t.Fatalf("%q %v", res.Segments, err)
	}
}

func TestTranslateDetectedAndPerSegmentFailure(t *testing.T) {
	a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) {
		reply(w, 200, `{"translations":[{"translatedText":"eins","detectedLanguageCode":"EN"},{"translatedText":""}]}`)
	}, nil)
	r := req(providers.MarkupPlain, "one", "two")
	r.Source = ""
	res, err := a.Translate(t.Context(), r)
	if err != nil || res.Detected[0] != "en" || res.Errs[0] != nil || !errors.Is(res.Errs[1], providers.ErrTransient) || res.BilledChars != 3 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestTranslateCountMismatchIsTransient(t *testing.T) {
	a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, 200, `{"translations":[]}`) }, nil)
	_, err := a.Translate(t.Context(), req(providers.MarkupPlain, "a"))
	if !errors.Is(err, providers.ErrBadResponse) || providers.Classify(err) != providers.ClassTransient {
		t.Fatalf("%v", err)
	}
}

func TestTranslateLimitsNoCall(t *testing.T) {
	a, d := newRig(t, echo, func(c *google.Config) { c.MaxChars, c.MaxSegs = 10, 2 })
	for _, segs := range [][]string{{"a", "b", "c"}, {strings.Repeat("é", 11)}, {"123456", "123456"}} {
		if _, err := a.Translate(t.Context(), req(providers.MarkupPlain, segs...)); !errors.Is(err, providers.ErrTooLarge) {
			t.Fatalf("%q: %v", segs, err)
		}
	}
	if _, err := a.Translate(t.Context(), req(providers.MarkupPlain, strings.Repeat("é", 10))); err != nil || len(d.seen()) != 1 {
		t.Fatalf("limit is inclusive in characters, not bytes: %v", err)
	}
}

func TestTranslateRefusals(t *testing.T) {
	a, d := newRig(t, echo, nil)
	g := req(providers.MarkupPlain, "a")
	g.NativeGlossaryID = "gl"
	bad := req(providers.MarkupPlain, "a")
	bad.Target = "d e"
	if _, err := a.Translate(t.Context(), g); !errors.Is(err, providers.ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := a.Translate(t.Context(), bad); !errors.Is(err, providers.ErrBadLang) || len(d.seen()) != 0 {
		t.Fatal(err)
	}
	if _, err := a.SyncGlossary(t.Context(), providers.NativeGlossary{}); !errors.Is(err, providers.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestTranslateAllBlankNoCall(t *testing.T) {
	a, d := newRig(t, echo, nil)
	res, err := a.Translate(t.Context(), req(providers.MarkupPlain, "", " "))
	if err != nil || res.BilledChars != 0 || len(d.seen()) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestTranslateContextCancel(t *testing.T) {
	release := make(chan struct{})
	a, _ := newRig(t, func(http.ResponseWriter, *http.Request, call) { <-release }, nil)
	t.Cleanup(func() { close(release) })
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(20*time.Millisecond, cancel)
	_, err := a.Translate(ctx, req(providers.MarkupPlain, "a"))
	if !errors.Is(err, context.Canceled) || providers.Classify(err) != providers.ClassCanceled {
		t.Fatalf("%v", err)
	}
}

func TestTranslateTimeoutIsTransient(t *testing.T) {
	release := make(chan struct{})
	a, _ := newRig(t, func(http.ResponseWriter, *http.Request, call) { <-release }, func(c *google.Config) { c.Timeout = 30 * time.Millisecond })
	t.Cleanup(func() { close(release) })
	_, err := a.Translate(t.Context(), req(providers.MarkupPlain, "a"))
	if providers.Classify(err) != providers.ClassTransient || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("%v", err)
	}
}
