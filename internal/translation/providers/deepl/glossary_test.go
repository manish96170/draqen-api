package deepl_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/deepl"
)

func glossaryRig(t *testing.T) (*deepl.Adapter, *rewrite) {
	return newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) {
		reply(w, 201, `{"glossary_id":"def-456","name":"n","ready":true}`)
	}, nil)
}

func TestSyncGlossary(t *testing.T) {
	a, d := glossaryRig(t)
	id, err := a.SyncGlossary(t.Context(), providers.NativeGlossary{
		ID: deepl.GlossaryRef("en-GB", "pt-BR", "Product terms"), Pairs: map[string]string{"zeta": "z", "alpha": "a b"}})
	if err != nil || id != "def-456" {
		t.Fatalf("%q %v", id, err)
	}
	c := d.calls()[0]
	b := c.json(t)
	if c.Path != "/v2/glossaries" || b["source_lang"] != "en" || b["target_lang"] != "pt" || b["name"] != "Product terms" ||
		b["entries_format"] != "tsv" || b["entries"] != "alpha\ta b\nzeta\tz\n" {
		t.Fatalf("%v", b)
	}
	if c.Header.Get("Authorization") == "" {
		t.Fatal("no auth header")
	}
}

func TestSyncGlossaryRejections(t *testing.T) {
	a, d := glossaryRig(t)
	ref := deepl.GlossaryRef("en", "de", "n")
	cases := []struct {
		g    providers.NativeGlossary
		want providers.Class
	}{
		{providers.NativeGlossary{ID: "nocolons", Pairs: map[string]string{"a": "b"}}, providers.ClassUnsupported},
		{providers.NativeGlossary{ID: ref}, providers.ClassUnsupported},
		{providers.NativeGlossary{ID: deepl.GlossaryRef("en", "de", "bad\nname"), Pairs: map[string]string{"a": "b"}}, providers.ClassUnsupported},
		{providers.NativeGlossary{ID: deepl.GlossaryRef("!", "de", "n"), Pairs: map[string]string{"a": "b"}}, providers.ClassBadLang},
		{providers.NativeGlossary{ID: ref, Pairs: map[string]string{"a\tb": "c"}}, providers.ClassUnsupported},
		{providers.NativeGlossary{ID: ref, Pairs: map[string]string{"a": "c\nd\te"}}, providers.ClassUnsupported},
		{providers.NativeGlossary{ID: ref, Pairs: map[string]string{"a": ""}}, providers.ClassUnsupported},
		{providers.NativeGlossary{ID: ref, Pairs: map[string]string{"a": strings.Repeat("x", 2<<20)}}, providers.ClassTooLarge},
	}
	for i, c := range cases {
		if _, err := a.SyncGlossary(t.Context(), c.g); providers.Classify(err) != c.want {
			t.Errorf("%d: %v", i, err)
		}
	}
	if len(d.calls()) != 0 {
		t.Fatal("call made for a rejected glossary")
	}
}

func TestSyncGlossaryBadReplies(t *testing.T) {
	for _, body := range []string{`{}`, `{"glossary_id":"a b"}`, `{"glossary_id":"../x"}`, `[`} {
		a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, 201, body) }, nil)
		_, err := a.SyncGlossary(t.Context(), providers.NativeGlossary{ID: deepl.GlossaryRef("en", "de", "n"), Pairs: map[string]string{"a": "b"}})
		if providers.Classify(err) != providers.ClassTransient {
			t.Errorf("%s: %v", body, err)
		}
	}
	a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { reply(w, 456, `{}`) }, nil)
	_, err := a.SyncGlossary(t.Context(), providers.NativeGlossary{ID: deepl.GlossaryRef("en", "de", "n"), Pairs: map[string]string{"a": "b"}})
	if providers.Classify(err) != providers.ClassQuota {
		t.Fatal(err)
	}
}
