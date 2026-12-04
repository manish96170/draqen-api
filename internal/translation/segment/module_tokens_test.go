package segment

import (
	"math/rand"
	"strings"
	"testing"
)

func mustRender(t *testing.T, m Mode, k Kind, n int) string {
	t.Helper()
	s, err := Render(m, k, n)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRenderGoldens(t *testing.T) {
	cases := []struct {
		m    Mode
		k    Kind
		n    int
		want string
	}{
		{Plain, KindProtected, 3, "\u27e6p3\u27e7"},
		{Plain, KindGlossary, 1, "\u27e6g1\u27e7"},
		{Plain, KindRun, 2, "\u27e6r2\u27e7"},
		{XML, KindProtected, 3, `<x id="p3"/>`},
		{XML, KindGlossary, 1, `<x id="g1"/>`},
		{XML, KindRun, 2, `<r id="r2">`},
	}
	for _, c := range cases {
		if got := mustRender(t, c.m, c.k, c.n); got != c.want {
			t.Errorf("Render(%v,%c,%d) = %q, want %q", c.m, c.k, c.n, got, c.want)
		}
	}
	if got := RenderClose(Plain, 2); got != "\u27e6/r2\u27e7" {
		t.Errorf("plain close = %q", got)
	}
	if got := RenderClose(XML, 2); got != "</r>" {
		t.Errorf("xml close = %q", got)
	}
}

func TestRenderRejectsBadInput(t *testing.T) {
	for _, c := range []struct {
		m Mode
		k Kind
		n int
	}{{Plain, 'x', 1}, {XML, 0, 1}, {Plain, KindProtected, -1}, {Mode(9), KindProtected, 1}} {
		if s, err := Render(c.m, c.k, c.n); err == nil || s != "" {
			t.Errorf("Render(%v,%c,%d) = %q, %v; want error", c.m, c.k, c.n, s, err)
		}
	}
}

func TestEscape(t *testing.T) {
	if got := EscapeText(XML, `a & b < c > d &amp;`); got != "a &amp; b &lt; c &gt; d &amp;amp;" {
		t.Errorf("escape = %q", got)
	}
	if got := UnescapeText(XML, "&amp;lt; &lt;b&gt; &quot;"); got != "&lt; <b> &quot;" {
		t.Errorf("unescape = %q", got)
	}
	if EscapeText(Plain, "<&>") != "<&>" || UnescapeText(Plain, "&amp;") != "&amp;" {
		t.Error("plain mode must not change text")
	}
}

func TestRoundTripSeededCorpus(t *testing.T) {
	rng := rand.New(rand.NewSource(24))
	const alphabet = "abc XYZ\u00e9\u4e2d&<>;.,\n"
	text := func() string {
		var b strings.Builder
		for i := rng.Intn(6); i > 0; i-- {
			b.WriteRune([]rune(alphabet)[rng.Intn(len([]rune(alphabet)))])
		}
		return b.String()
	}
	for iter := 0; iter < 300; iter++ {
		for _, m := range []Mode{Plain, XML} {
			var sb strings.Builder
			var wants []want
			for i, n := 0, 1+rng.Intn(6); i < n; i++ {
				tx := text()
				sb.WriteString(EscapeText(m, tx))
				k := []Kind{KindProtected, KindGlossary, KindRun}[rng.Intn(3)]
				id := rng.Intn(1000)
				sb.WriteString(mustRender(t, m, k, id))
				wants = append(wants, want{k, id, map[bool]Role{true: Open, false: Atom}[k == KindRun], true})
				if k == KindRun {
					tx2 := text()
					sb.WriteString(EscapeText(m, tx2) + RenderClose(m, id))
					wants = append(wants, want{KindRun, id, Close, true})
				}
			}
			checkRoundTrip(t, m, sb.String(), wants)
		}
	}
}

func checkRoundTrip(t *testing.T, m Mode, s string, wants []want) {
	t.Helper()
	got := mustScan(t, s)
	if len(got) != len(wants) {
		t.Fatalf("mode %v %q: %d tokens, want %d", m, s, len(got), len(wants))
	}
	for i, g := range got {
		w := wants[i]
		if m == XML && w.role == Close {
			w.n = -1
		}
		if g.Kind != w.kind || g.Role != w.role || g.N != w.n || !g.Valid {
			t.Fatalf("mode %v token %d = %+v, want %+v (%q)", m, i, g, w, s)
		}
	}
	if m == XML && strings.ContainsAny(strings.NewReplacer("&amp;", "", "&lt;", "", "&gt;", "").Replace(stripTokens(s, got)), "&<>") {
		t.Fatalf("unescaped text left in %q", s)
	}
}

func stripTokens(s string, ts []Token) string {
	var b strings.Builder
	pos := 0
	for _, t := range ts {
		b.WriteString(s[pos:t.Start])
		pos = t.End
	}
	b.WriteString(s[pos:])
	return b.String()
}
