package glossary

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

var fuzzSeeds = []string{"", "Draqen backlog", "東京タワー café كلمة", "see https://x.example/draqen @draqen DQ-12", "⟦p1⟧ ⟦g0⟧ &amp; <x id=\"g0\"/>",
	"continuous delivery delivery", "a\xffb", "ﬁ İ cafe\u0301", "<r id=\"r0\"></r>", "&lt;&gt;&amp;"}

// FuzzProtectRestore: whatever the text, Protect keeps the text apart from the matches, an identity translation
// restores it, and TranslateSegment with the identity never fails.
func FuzzProtectRestore(f *testing.F) {
	for _, s := range fuzzSeeds {
		f.Add(s, false)
		f.Add(s, true)
	}
	a, rs := propFixture(f)
	f.Fuzz(func(t *testing.T, src string, xml bool) {
		m := modes[0]
		if xml {
			m = modes[1]
		}
		b, err := segment.ExtractText(src, segment.Options{Mode: m})
		if err != nil {
			return
		}
		p, err := Protect(b, plan(a, rs, "es", m))
		if err != nil {
			if errors.Is(err, ErrTooManyCandidates) || errors.Is(err, ErrTooManyBlock) {
				return
			}
			t.Fatal(err)
		}
		if withoutG(p) != b.Source {
			t.Fatalf("%q: protected %q loses text", src, p.Text)
		}
		if _, err := Restore(p.Text, p); err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		o, err := TranslateSegment(t.Context(), &fake{fn: identity}, input(b, a, rs, m))
		if err != nil || o.Failed {
			t.Fatalf("%q: %v %+v", src, err, o)
		}
	})
}

// FuzzRestore: whatever a provider returns, Restore never panics and a success is a text the segment validator
// accepts with no glossary token left in it.
func FuzzRestore(f *testing.F) {
	for _, s := range fuzzSeeds {
		f.Add(s)
	}
	f.Add("Open the ⟦r0⟧⟦g2⟧ now⟦/r0⟧ and see ⟦p1⟧ about ⟦g3⟧.")
	f.Add(`Open the <r id="r0"><x id="g2"/> now</r> and see <x id="p1"/> about <x id="g3"/>.`)
	fixed := []Protected{restoreFixture(f, modes[0]), restoreFixture(f, modes[1])}
	f.Fuzz(func(t *testing.T, translated string) {
		for i, m := range modes {
			p := fixed[i]
			r, err := Restore(translated, p)
			if err != nil {
				continue
			}
			if verr := segment.Validate(p.Block, m, r.Text); verr != nil {
				t.Fatalf("%q restored to %q: %v", translated, r.Text, verr)
			}
			if toks, _ := segment.Scan(r.Text); len(toks) != len(p.Block.Atoms)+2*len(p.Block.Runs) {
				t.Fatalf("%q: %q has a glossary or extra token", translated, r.Text)
			}
		}
	})
}
