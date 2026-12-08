package glossary

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

func restoreText(t *testing.T, p Protected) string {
	t.Helper()
	r, err := Restore(p.Text, p)
	if err != nil {
		t.Fatalf("Restore(%q): %v", p.Text, err)
	}
	return r.Text
}

func TestProtectRestoreGolden(t *testing.T) {
	es := []Entry{ent(1, "backlog", ModeWord), ent(2, "Draqen", ModeExact), ent(3, "continuous delivery", ModeWord),
		ent(4, "delivery", ModeWord), ent(5, "東京", ModeWord), ent(6, "كلمة", ModeWord), ent(7, "tool", ModeCaseInsensitive)}
	a := mustBuild(t, es...)
	rs := Rules{eid(1): repl("es", "cartera"), eid(3): repl("es", "entrega continua"), eid(4): repl("es", "entrega"),
		eid(5): repl("en", "Tokyo"), eid(6): repl("en", "word"), eid(7): repl("pt", "ferramenta")}
	cases := []struct{ name, src, target, prot, want string }{
		{"keep", "Welcome to Draqen now", "es", "Welcome to ⟦g0⟧ now", "Welcome to Draqen now"},
		{"exact is case sensitive", "draqen Draqen", "es", "draqen ⟦g0⟧", "draqen Draqen"},
		{"replace", "Open the backlog", "es", "Open the ⟦g0⟧", "Open the cartera"},
		{"word ignores case, keeps no casing", "Backlog first", "es", "⟦g0⟧ first", "cartera first"},
		{"word needs boundary", "backlogs", "es", "backlogs", "backlogs"},
		{"missing language keeps", "backlog", "fr", "⟦g0⟧", "backlog"},
		{"longest wins", "continuous delivery today", "es", "⟦g0⟧ today", "entrega continua today"},
		{"shorter alone", "a delivery", "es", "a ⟦g0⟧", "a entrega"},
		{"base language fallback", "tool", "pt-BR", "⟦g0⟧", "ferramenta"},
		{"substring mode", "toolbox", "pt", "⟦g0⟧box", "ferramentabox"},
		{"CJK without spaces", "東京タワーに行く", "en", "⟦g0⟧タワーに行く", "Tokyoタワーに行く"},
		{"RTL", "مرحبا كلمة جيدة", "en", "مرحبا ⟦g0⟧ جيدة", "مرحبا word جيدة"},
		{"whole segment", "Draqen", "es", "⟦g0⟧", "Draqen"},
	}
	for _, c := range cases {
		p := protect(t, plainBlock(t, c.src, segment.Plain), plan(a, rs, c.target, segment.Plain))
		if p.Text != c.prot {
			t.Errorf("%s: protected %q, want %q", c.name, p.Text, c.prot)
		}
		if g := restoreText(t, p); g != c.want {
			t.Errorf("%s: restored %q, want %q", c.name, g, c.want)
		}
	}
}

func TestProtectStatuses(t *testing.T) {
	a := mustBuild(t, ent(1, "alpha", ModeWord), ent(2, "beta", ModeWord), ent(3, "gamma", ModeWord), ent(4, "delta", ModeWord))
	big := make([]byte, MaxReplacementBytes+1)
	for i := range big {
		big[i] = 'x'
	}
	rs := Rules{eid(2): repl("es", "b"), eid(3): repl("es", ""), eid(4): repl("es", string(big))}
	p := protect(t, plainBlock(t, "alpha beta gamma delta", segment.Plain), plan(a, rs, "es", segment.Plain))
	r, err := Restore(p.Text, p)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{StatusKeep, StatusReplace, StatusKeepFallback, StatusKeepFallback}
	for i, w := range want {
		if r.Applied[i].Status != w {
			t.Errorf("term %d: status %q want %q", i, r.Applied[i].Status, w)
		}
	}
	if r.Text != "alpha b gamma delta" || r.Applied[1].Target != "b" || r.Applied[0].Source != "alpha" {
		t.Errorf("got %q %+v", r.Text, r.Applied)
	}
}

func TestProtectScopeTieCustomerWins(t *testing.T) {
	w, c := ent(1, "term", ModeWord), ent(2, "term", ModeWord)
	c.Scope = ScopeCustomer
	a := mustBuild(t, w, c)
	rs := Rules{eid(1): repl("es", "ws"), eid(2): repl("es", "cust")}
	p := protect(t, plainBlock(t, "a term", segment.Plain), plan(a, rs, "es", segment.Plain))
	if g := restoreText(t, p); g != "a cust" {
		t.Fatalf("got %q", g)
	}
}

func TestProtectBlocksTokensAndURLs(t *testing.T) {
	a := mustBuild(t, ent(1, "draqen", ModeCaseInsensitive), ent(2, "p1", ModeCaseInsensitive))
	for _, m := range modes {
		b := plainBlock(t, "see https://draqen.example/x and @draqen p1 draqen", m)
		p := protect(t, b, plan(a, nil, "es", m))
		toks, _ := segment.Scan(p.Text)
		if len(toks) != len(b.Atoms)+2*len(b.Runs)+2 || len(p.Tokens) != 2 {
			t.Errorf("mode %d: %q has %d tokens, %d glossary", m, p.Text, len(toks), len(p.Tokens))
		}
		for id, tk := range p.Tokens {
			if _, clash := b.Atoms[tk.N]; clash || id != "g"+itoa(tk.N) || tk.N < b.NextID {
				t.Errorf("token %s collides with the block (NextID %d)", id, b.NextID)
			}
		}
	}
}

func TestProtectXMLEscapes(t *testing.T) {
	a := mustBuild(t, ent(1, "amp", ModeCaseInsensitive), ent(2, "rd", ModeWord))
	rs := Rules{eid(2): repl("es", "I+D <&>")}
	b := plainBlock(t, "a & b rd amp", segment.XML)
	p := protect(t, b, plan(a, rs, "es", segment.XML))
	want := `a &amp; b <x id="g0"/> <x id="g1"/>`
	if p.Text != want {
		t.Fatalf("protected %q want %q (an entity must not match)", p.Text, want)
	}
	if g := restoreText(t, p); g != `a &amp; b I+D &lt;&amp;&gt; amp` {
		t.Fatalf("restored %q", g)
	}
}
