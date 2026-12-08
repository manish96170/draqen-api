package glossary

import (
	"testing"
	"unicode/utf8"
)

func FuzzMatch(f *testing.F) {
	for _, s := range []string{"", "cat's cat-food", "東京ありがとう", "ﬁnance İstanbul ＡＢＣ", "a\xffb", "continuous  delivery pipeline"} {
		f.Add(s, "cat")
	}
	a := mustBuild(f, ent(1, "cat", ModeWord), ent(2, "continuous delivery", ModeExact), ent(3, "東京", ModeWord),
		ent(4, "finance", ModeCaseInsensitive), ent(5, `\w+-\d+`, ModeRegex), ent(6, "istanbul", ModeWord))
	f.Fuzz(func(t *testing.T, text, term string) {
		ms := a.Match(text, Options{})
		prev := 0
		for _, m := range ms {
			if m.Start < prev || m.End <= m.Start || m.End > len(text) {
				t.Fatalf("bad matches %+v for %q", ms, text)
			}
			prev = m.End
		}
		if utf8.ValidString(term) && len(term) < 40 {
			if b, err := Build([]Entry{ent(9, term, ModeWord)}); err == nil {
				b.Match(text, Options{})
			}
		}
	})
}
