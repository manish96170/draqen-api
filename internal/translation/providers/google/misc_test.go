package google_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/google"
)

func TestCode(t *testing.T) {
	for in, want := range map[string]string{"de": "de", "pt-BR": "pt", "EN-us": "en", "zh": "zh-CN", "zh-Hans-CN": "zh-CN", "zh-TW": "zh-TW", "zh-Hant": "zh-TW"} {
		if got, err := google.Code(in); err != nil || got != want {
			t.Errorf("%s: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"", "d", "de_DE", "de-", "de en"} {
		if _, err := google.Code(in); !errors.Is(err, providers.ErrBadLang) {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestCapsAndRegistry(t *testing.T) {
	a, _ := newRig(t, echo, nil)
	c := a.Caps()
	if a.Kind() != providers.KindGoogle || c.Markup != providers.MarkupXML || !c.Detects || c.NativeGlossary || c.LocalOnly ||
		c.MaxCharsPerReq != google.DefaultMaxChars || c.MaxSegsPerReq != google.DefaultMaxSegs {
		t.Fatalf("%+v", c)
	}
	reg := providers.NewRegistry(nil, providers.BreakerConfig{})
	if err := reg.Register("g", 1, a); err != nil {
		t.Fatal(err)
	}
}

func TestLanguagesAndTest(t *testing.T) {
	a, d := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) {
		reply(w, 200, `{"languages":[{"languageCode":"DE","supportTarget":true},{"languageCode":"xx"},{"languageCode":"fr","supportTarget":true}]}`)
	}, nil)
	l, err := a.Caps().Langs(t.Context())
	if err != nil || len(l) != 2 || l[0] != "de" || d.seen()[0].Path != "/v3/projects/proj-1/locations/global/supportedLanguages" {
		t.Fatalf("%v %v", l, err)
	}
	if err := a.Test(t.Context()); err != nil {
		t.Fatal(err)
	}
	empty, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, 200, `{}`) }, nil)
	if err := empty.Test(t.Context()); !errors.Is(err, providers.ErrBadResponse) {
		t.Fatal(err)
	}
	bad, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, 401, `{}`) }, nil)
	if err := bad.Test(t.Context()); !errors.Is(err, providers.ErrAuth) {
		t.Fatal(err)
	}
}

func TestDetect(t *testing.T) {
	a, d := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) {
		reply(w, 200, `{"languages":[{"languageCode":"FR","confidence":0.9}]}`)
	}, func(c *google.Config) { c.MaxChars = 20 })
	got, err := a.Detect(t.Context(), []string{"bonjour", " "})
	if err != nil || got[0].Lang != "fr" || got[0].Confidence != 0.9 || got[1].Lang != "" || len(d.seen()) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := a.Detect(t.Context(), make([]string, 33)); !errors.Is(err, providers.ErrTooLarge) {
		t.Fatal(err)
	}
	if _, err := a.Detect(t.Context(), []string{"123456789012345678901"}); !errors.Is(err, providers.ErrTooLarge) {
		t.Fatal(err)
	}
	none, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, 200, `{"languages":[]}`) }, nil)
	if _, err := none.Detect(t.Context(), []string{"x"}); !errors.Is(err, providers.ErrBadResponse) {
		t.Fatal(err)
	}
}

func TestOversizedAndTrailingBodyRejected(t *testing.T) {
	for _, b := range []string{`{"translations":[{"translatedText":"a"}]} {}`, `not json`} {
		a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, 200, b) }, nil)
		if _, err := a.Translate(t.Context(), req(providers.MarkupPlain, "a")); !errors.Is(err, providers.ErrBadResponse) {
			t.Fatalf("%q: %v", b, err)
		}
	}
}
