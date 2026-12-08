package segment

import (
	"strings"
	"testing"
)

func TestUnescapeProviderOutput(t *testing.T) {
	for in, want := range map[string]string{
		"it&#39;s &quot;ok&quot; &apos;x&apos;": `it's "ok" 'x'`,
		"&#x27;&#X3C;&#60;&#x1F389;":            "'<<🎉",
		"&amp;#39; &amp;quot;":                  "&#39; &quot;",
		"&#0; &#xD800; &#x110000; &#; &#xZ;":    "&#0; &#xD800; &#x110000; &#; &#xZ;",
		"&unknown; & &amp &lt":                  "&unknown; & &amp &lt",
		"&#99999999999999999999;":               "&#99999999999999999999;",
		"&":                                     "&",
		"日本&gt;語&#x65E5;":                       "日本>語日",
	} {
		if got := UnescapeText(XML, in); got != want {
			t.Errorf("Unescape(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEscapeUnescapeRoundTrip(t *testing.T) {
	for _, s := range []string{"a&b<c>d", "&amp;", "&#39;", "&quot;&lt;", "&&&;;", "x&#x27;y", strings.Repeat("&", 50)} {
		if got := UnescapeText(XML, EscapeText(XML, s)); got != s {
			t.Errorf("round trip %q = %q", s, got)
		}
	}
}

func TestRebuildDecodesProviderEntities(t *testing.T) {
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"It is fine"}]}]}`
	ex := mustExtract(t, doc, Options{Mode: XML})
	out := mustRebuild(t, ex, []string{"C&#39;est &quot;bien&quot; &amp; beau"})
	if !strings.Contains(out, `C'est \"bien\" & beau`) {
		t.Fatal(out)
	}
}
