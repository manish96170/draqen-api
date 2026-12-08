package glossary

import (
	"math/rand"
	"strings"
	"testing"
)

const alphabet = "abc _-"

func randStr(r *rand.Rand, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = alphabet[r.Intn(len(alphabet))]
	}
	return string(b)
}

func randEntries(r *rand.Rand) []Entry {
	var es []Entry
	for i := 0; i < 1+r.Intn(8); i++ {
		term := strings.TrimSpace(randStr(r, 1+r.Intn(4)))
		if term == "" || strings.Contains(term, "  ") {
			continue
		}
		e := ent(i+1, term, Mode(r.Intn(3)))
		e.Scope, e.Priority = Scope(r.Intn(3)), r.Intn(3)
		es = append(es, e)
	}
	return es
}

func isWord(c byte) bool { return c == '_' || c >= 'a' && c <= 'z' }

// occurrences is the brute-force candidate set for the ASCII alphabet.
func occurrences(es []Entry, text string) (out [][2]int) {
	for _, e := range es {
		for s := 0; s+len(e.Term) <= len(text); s++ {
			end := s + len(e.Term)
			if !strings.EqualFold(text[s:end], e.Term) || e.Mode == ModeExact && text[s:end] != e.Term {
				continue
			}
			if e.Mode != ModeCaseInsensitive && (s > 0 && isWord(text[s-1]) || end < len(text) && isWord(text[end])) {
				continue
			}
			out = append(out, [2]int{s, end})
		}
	}
	return out
}

func TestPropertyNoOverlapLongestWinsStable(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for iter := 0; iter < 3000; iter++ {
		es, text := randEntries(r), randStr(r, r.Intn(30))
		a := mustBuild(t, es...)
		ms := run(t, a, text, Options{})
		for i, m := range ms {
			if m.Start >= m.End || i > 0 && ms[i-1].End > m.Start {
				t.Fatalf("overlap or order: %+v in %q", ms, text)
			}
		}
		for _, c := range occurrences(es, text) {
			if !dominated(ms, c) {
				t.Fatalf("candidate %v of %q not covered by an equal or longer match: %+v entries=%+v", c, text, ms, es)
			}
		}
		r.Shuffle(len(es), func(i, j int) { es[i], es[j] = es[j], es[i] })
		b := mustBuild(t, es...)
		if !sameMatches(ms, run(t, b, text, Options{})) {
			t.Fatalf("entry order changed the result for %q", text)
		}
	}
}

func dominated(ms []Match, c [2]int) bool {
	for _, m := range ms {
		if m.Start < c[1] && c[0] < m.End && m.End-m.Start >= c[1]-c[0] {
			return true
		}
	}
	return false
}

func sameMatches(x, y []Match) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i].Start != y[i].Start || x[i].End != y[i].End || x[i].Entry.ID != y[i].Entry.ID {
			return false
		}
	}
	return true
}
