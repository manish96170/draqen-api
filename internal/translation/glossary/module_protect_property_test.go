package glossary

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

var frags = []string{"draqen", "Draqen", "DRAQEN", "backlog", "backlogs", "continuous delivery", "delivery", "東京", "東京タワー",
	"كلمة", "مرحبا", "café", "cafe\u0301", " ", "  ", "-", "'", "a", "b1", "https://x.example/draqen?a=1", "@draqen", "me@x.example",
	"DQ-12", ":smile:", "⟦p1⟧", "⟦", "⟧", "&", "&amp;", "<x id=\"g0\"/>", "</r>", "<", ">", "\n", "🙂", "ﬁ", "İ", "\xff"}

func randText(r *rand.Rand) string {
	var sb strings.Builder
	for i, n := 0, r.Intn(12); i < n; i++ {
		sb.WriteString(frags[r.Intn(len(frags))])
	}
	return sb.String()
}

func propFixture(t testing.TB) (*Automaton, Rules) {
	a := mustBuild(t, ent(1, "draqen", ModeWord), ent(2, "backlog", ModeWord), ent(3, "continuous delivery", ModeCaseInsensitive),
		ent(4, "delivery", ModeWord), ent(5, "東京", ModeWord), ent(6, "كلمة", ModeWord), ent(7, "cafe", ModeCaseInsensitive),
		ent(8, `DQ-\d+`, ModeRegex), ent(9, "x id", ModeCaseInsensitive), ent(10, "p1", ModeCaseInsensitive))
	rs := Rules{eid(2): repl("es", "cartera"), eid(3): repl("es", "entrega continua"), eid(5): repl("es", "Tokio"),
		eid(6): repl("es", "palabra"), eid(7): repl("es", "<b>&"), eid(8): repl("es", "⟦p1⟧"), eid(9): repl("es", "p1 &amp;")}
	return a, rs
}

func cases() int {
	if raceOn {
		return 4000
	}
	return 100000
}

// withoutG puts the original text back in place of every glossary token.
func withoutG(p Protected) string {
	toks, _ := segment.Scan(p.Text)
	var sb strings.Builder
	pos := 0
	for _, t := range toks {
		if t.Kind == segment.KindGlossary {
			sb.WriteString(p.Text[pos:t.Start] + p.Tokens[t.ID()].Original)
			pos = t.End
		}
	}
	return sb.String() + p.Text[pos:]
}

func checkProtected(t *testing.T, src string, b segment.Block, p Protected) {
	t.Helper()
	if withoutG(p) != b.Source {
		t.Fatalf("%q: glossary tokens back give %q, want %q", src, withoutG(p), b.Source)
	}
	toks, _ := segment.Scan(p.Text)
	seen := map[string]bool{}
	for _, tk := range toks {
		if !tk.Valid || seen[tk.ID()] && tk.Role != segment.Close {
			t.Fatalf("%q: token collision in %q", src, p.Text)
		}
		seen[tk.ID()] = true
		if _, isG := p.Tokens[tk.ID()]; tk.Kind == segment.KindGlossary && (!isG || tk.N < b.NextID) {
			t.Fatalf("%q: bad glossary id %s in %q", src, tk.ID(), p.Text)
		}
	}
	if len(toks) != len(b.Atoms)+2*len(b.Runs)+len(p.Tokens) {
		t.Fatalf("%q: %d tokens in %q", src, len(toks), p.Text)
	}
}

func TestPropertyProtectRestore(t *testing.T) {
	a, rs := propFixture(t)
	r := rand.New(rand.NewSource(24))
	for i := 0; i < cases(); i++ {
		src, m := randText(r), modes[i%2]
		b, err := segment.ExtractText(src, segment.Options{Mode: m})
		if err != nil {
			continue
		}
		p := protect(t, b, plan(a, nil, "es", m))
		checkProtected(t, src, b, p)
		if got := restoreText(t, p); got != b.Source {
			t.Fatalf("identity: %q restored to %q, want %q", src, got, b.Source)
		}
		if i%10 == 0 {
			p = protect(t, b, plan(a, rs, "es", m))
			checkProtected(t, src, b, p)
			if _, err := Restore(p.Text, p); err != nil {
				t.Fatalf("%q with replacements: %v", src, err)
			}
		}
	}
}

func TestPropertyDamageIsCaught(t *testing.T) {
	a, rs := propFixture(t)
	r := rand.New(rand.NewSource(7))
	hits := 0
	for i := 0; i < cases()/20; i++ {
		m := modes[i%2]
		b, err := segment.ExtractText(randText(r), segment.Options{Mode: m})
		if err != nil {
			continue
		}
		p := protect(t, b, plan(a, rs, "es", m))
		for id := range p.Tokens {
			tok, _ := segment.Render(m, segment.KindGlossary, p.Tokens[id].N)
			if _, err := Restore(strings.Replace(p.Text, tok, "", 1), p); err == nil {
				t.Fatalf("dropped %s from %q not caught", id, p.Text)
			}
			if _, err := Restore(p.Text+tok, p); err == nil {
				t.Fatalf("duplicated %s in %q not caught", id, p.Text)
			}
			hits++
		}
	}
	if hits == 0 {
		t.Fatal("the generator produced no glossary token")
	}
}
