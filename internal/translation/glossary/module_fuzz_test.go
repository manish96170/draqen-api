package glossary

import (
	"errors"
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
		ms, err := a.Match(text, Options{})
		if err != nil {
			if !errors.Is(err, ErrTooManyCandidates) {
				t.Fatal(err)
			}
			return
		}
		prev := 0
		for _, m := range ms {
			if m.Start < prev || m.End <= m.Start || m.End > len(text) {
				t.Fatalf("bad matches %+v for %q", ms, text)
			}
			prev = m.End
		}
		if utf8.ValidString(term) && len(term) < 40 {
			if b, err := Build([]Entry{ent(9, term, ModeWord)}); err == nil {
				_, _ = b.Match(text, Options{})
			}
		}
	})
}
