package libretranslate_test

import (
	"net/http"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/libretranslate"
)

func TestCodeGolden(t *testing.T) {
	cases := map[string]string{
		"en": "en", "en-GB": "en", "en-AU": "en", "es-MX": "es", "fr-CA": "fr", "de": "de",
		"pt": "pt", "pt-BR": "pt-BR", "pt-br": "pt-BR", "pt-PT": "pt",
		"zh": "zh-Hans", "zh-CN": "zh-Hans", "zh-Hans": "zh-Hans", "zh-TW": "zh-Hant", "zh-HK": "zh-Hant", "zh-Hant": "zh-Hant",
		"no": "nb", "nb": "nb", "nn": "nb", "iw": "he", "fil": "tl", "ja": "ja",
	}
	for in, want := range cases {
		if got, err := libretranslate.Code(in); err != nil || got != want {
			t.Errorf("%q: %q, %v (want %q)", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "e", "en_US", "en-", "x y", "en-GB\n", "1234"} {
		if _, err := libretranslate.Code(bad); providers.Classify(err) != providers.ClassBadLang {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestLanguagesAndTest(t *testing.T) {
	a, d := newRig(t, func(w http.ResponseWriter, _ *http.Request, c call) {
		if c.Path != "/languages" || c.Method != "GET" {
			reply(w, 404, `{}`)
			return
		}
		reply(w, 200, `[{"code":"en","name":"English"},{"code":"de","name":"German"},{"code":""}]`)
	}, nil)
	l, err := a.Caps().Langs(t.Context())
	if err != nil || len(l) != 2 || l[0] != "en" || l[1] != "de" {
		t.Fatalf("%v %v", l, err)
	}
	if err := a.Test(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(d.calls()) != 2 {
		t.Fatalf("calls %d", len(d.calls()))
	}
	empty, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, 200, `[]`) }, nil)
	if err := empty.Test(t.Context()); err == nil {
		t.Fatal("empty language list passed Test")
	}
}

func TestDetect(t *testing.T) {
	a, d := newRig(t, func(w http.ResponseWriter, _ *http.Request, c call) {
		reply(w, 200, `[{"confidence":20,"language":"fr"},{"confidence":85,"language":"de"}]`)
	}, func(c *libretranslate.Config) { c.APIKey = secret(fixtureAuth) })
	got, err := a.Detect(t.Context(), []string{"hallo", " ", "x"})
	if err != nil || len(got) != 3 || got[0].Lang != "de" || got[0].Confidence != 0.85 || got[1].Lang != "" {
		t.Fatalf("%+v %v", got, err)
	}
	if len(d.calls()) != 2 || d.calls()[0].json(t)["api_key"] != fixtureAuth || d.calls()[0].Path != "/detect" {
		t.Fatalf("calls %+v", d.calls())
	}
	if _, err := a.Detect(t.Context(), make([]string, 101)); providers.Classify(err) != providers.ClassTooLarge {
		t.Fatal(err)
	}
}

func TestSyncGlossaryUnsupported(t *testing.T) {
	a, _ := newRig(t, echoTranslate, nil)
	if _, err := a.SyncGlossary(t.Context(), providers.NativeGlossary{}); providers.Classify(err) != providers.ClassUnsupported {
		t.Fatal(err)
	}
}

func TestLocalOnlyFollowsConfig(t *testing.T) {
	a, _ := newRig(t, echoTranslate, func(c *libretranslate.Config) { c.LocalOnly = true })
	if !a.Caps().LocalOnly || a.Kind() != providers.KindLibreTranslate {
		t.Fatal("LocalOnly/Kind")
	}
}
