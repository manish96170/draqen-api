package glossary

import (
	"encoding/binary"
	"testing"

	"github.com/google/uuid"
)

func eid(n int) uuid.UUID {
	var u uuid.UUID
	binary.BigEndian.PutUint64(u[8:], uint64(n))
	return u
}

func ent(n int, term string, mode Mode) Entry {
	return Entry{ID: eid(n), Scope: ScopeWorkspace, Mode: mode, Priority: 100, Term: term}
}

func mustBuild(t testing.TB, es ...Entry) *Automaton {
	t.Helper()
	a, err := Build(es)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// got renders matches as "text[id]" in order.
func got(a *Automaton, text string, opt Options) []string {
	var out []string
	ms, err := a.Match(text, opt)
	if err != nil {
		panic(err)
	}
	for _, m := range ms {
		out = append(out, text[m.Start:m.End]+"#"+string(rune('0'+int(m.Entry.ID[15]))))
	}
	return out
}

func eq(t *testing.T, name string, have, want []string) {
	t.Helper()
	if len(have) != len(want) {
		t.Fatalf("%s: got %q want %q", name, have, want)
	}
	for i := range have {
		if have[i] != want[i] {
			t.Fatalf("%s: got %q want %q", name, have, want)
		}
	}
}

func run(t testing.TB, a *Automaton, text string, opt Options) []Match {
	t.Helper()
	ms, err := a.Match(text, opt)
	if err != nil {
		t.Fatal(err)
	}
	return ms
}
