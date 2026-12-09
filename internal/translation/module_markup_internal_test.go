package translation

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/translation/segment"
)

func TestConvertModeRoundTrip(t *testing.T) {
	plain := "Hola ⟦r1⟧negrita ⟦p2⟧ aquí⟦/r1⟧ y ⟦p3⟧ <fin> & más"
	xml := `Hola <r id="r1">negrita <x id="p2"/> aquí</r> y <x id="p3"/> &lt;fin&gt; &amp; más`
	if got := convertMode(plain, segment.Plain, segment.XML); got != xml {
		t.Fatalf("plain to xml:\n%s\n%s", got, xml)
	}
	if got := convertMode(xml, segment.XML, segment.Plain); got != plain {
		t.Fatalf("xml to plain:\n%s\n%s", got, plain)
	}
	if got := convertMode(plain, segment.Plain, segment.Plain); got != plain {
		t.Fatal("same mode must not change the text")
	}
}

func TestConvertModeNestedRunsAndBadTokens(t *testing.T) {
	xml := `<r id="r1">a <r id="r2">b</r> c</r>`
	if got := convertMode(xml, segment.XML, segment.Plain); got != "⟦r1⟧a ⟦r2⟧b⟦/r2⟧ c⟦/r1⟧" {
		t.Fatalf("got %q", got)
	}
	for _, bad := range []string{"⟦ 7 ⟧ text", "x </r> y", "⟦/p1⟧"} {
		if got := convertMode(bad, segment.Plain, segment.XML); strings.Contains(got, "<x id") {
			t.Fatalf("%q must stay invalid, got %q", bad, got)
		}
	}
	if got := convertMode(strings.Repeat("⟦p1⟧", segment.MaxScanTokens+1), segment.Plain, segment.XML); !strings.HasPrefix(got, "⟦p1⟧") {
		t.Fatal("an unscannable text is returned as it is")
	}
}

func TestDetectLanguage(t *testing.T) {
	cases := []struct{ name, text, want string }{
		{"english", "Please reset my password because I cannot log in to the dashboard since yesterday morning and nothing works", "en"},
		{"german", "Ich kann mich seit gestern nicht mehr in mein Konto einloggen und brauche dringend Hilfe bitte", "de"},
		{"japanese", "日本語のテキストを翻訳する必要があります。よろしくお願いします。", "ja"},
		{"too short", "Hello there", ""},
		{"short but unambiguous script", "ありがとうございます", ""},
		{"twenty letters", "ありがとうございますありがとうございます", "ja"},
		{"only protected spans", "https://example.com/some/long/path/segment/here https://example.org/another/long/path/segment", ""},
		{"empty", "", ""},
	}
	for _, c := range cases {
		if d := DetectLanguage(c.text); d.Lang != c.want || (c.want != "" && d.Confidence < minDetectConf) {
			t.Errorf("%s: %+v want %q", c.name, d, c.want)
		}
	}
	long := strings.Repeat("Please reset my password because I cannot log in to the dashboard. ", 2000)
	if got, want := DetectLanguage(long), DetectLanguage(string([]rune(long)[:maxDetectRunes])); got != want {
		t.Fatalf("a long text is cut to %d runes: %+v vs %+v", maxDetectRunes, got, want)
	}
}

func TestBaseLangAndSameLanguage(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"pt-BR", "pt", true}, {"EN_us", "en-GB", true}, {"en", "es", false}, {"", "es", false}, {"", "", false}} {
		if sameLanguage(c.a, c.b) != c.want {
			t.Errorf("%q %q", c.a, c.b)
		}
	}
}

type stubLoader string

func (s stubLoader) Kind() string { return string(s) }
func (stubLoader) Load(_ context.Context, _ reqctx.Actor, _ uuid.UUID, _ string) (Content, error) {
	return Content{}, nil
}

func TestLoadersRegistry(t *testing.T) {
	r := NewLoaders()
	if err := r.Register(stubLoader("comment")); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(stubLoader("comment")); err == nil {
		t.Fatal("duplicate kind")
	}
	if err := r.Register(stubLoader("")); err == nil {
		t.Fatal("empty kind")
	}
	if err := r.Register(nil); err == nil {
		t.Fatal("nil loader")
	}
	_ = r.Register(stubLoader("issue"))
	if _, err := r.Get("kb_article"); err != ErrNoLoader {
		t.Fatalf("unknown kind: %v", err)
	}
	if l, err := r.Get("issue"); err != nil || l.Kind() != "issue" {
		t.Fatal(err)
	}
	if k := r.Kinds(); len(k) != 2 || k[0] != "comment" || k[1] != "issue" {
		t.Fatalf("kinds %v", k)
	}
}
