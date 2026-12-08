package glossary

import (
	"testing"

	"github.com/google/uuid"
)

func TestLongestWins(t *testing.T) {
	a := mustBuild(t, ent(1, "delivery", ModeWord), ent(2, "continuous delivery", ModeWord), ent(3, "pipeline", ModeWord))
	eq(t, "longest", got(a, "Continuous  Delivery pipeline, delivery", Options{}),
		[]string{"Continuous  Delivery#2", "pipeline#3", "delivery#1"})
}

func TestModes(t *testing.T) {
	text := "backlog Backlog backlogs"
	eq(t, "word", got(mustBuild(t, ent(1, "backlog", ModeWord)), text, Options{}), []string{"backlog#1", "Backlog#1"})
	eq(t, "exact", got(mustBuild(t, ent(1, "Backlog", ModeExact)), text, Options{}), []string{"Backlog#1"})
	eq(t, "ci", got(mustBuild(t, ent(1, "backlog", ModeCaseInsensitive)), text, Options{}), []string{"backlog#1", "Backlog#1", "backlog#1"})
}

func TestWordBoundaries(t *testing.T) {
	a := mustBuild(t, ent(1, "cat", ModeWord))
	eq(t, "boundaries", got(a, "concat cat's cat-food cat_ cat1 (cat) cat", Options{}),
		[]string{"cat#1", "cat#1", "cat#1", "cat#1"})
}

func TestCJKBoundarySkipped(t *testing.T) {
	a := mustBuild(t, ent(1, "東京", ModeWord), ent(2, "ありがとう", ModeExact), ent(3, "ไทย", ModeWord))
	eq(t, "cjk", got(a, "我住在東京很好。ありがとうございます ภาษาไทยดี", Options{}),
		[]string{"東京#1", "ありがとう#2", "ไทย#3"})
	eq(t, "latin next to han", got(mustBuild(t, ent(1, "ab", ModeWord)), "xab 漢ab ab", Options{}), []string{"ab#1"})
}

func TestNormalisation(t *testing.T) {
	a := mustBuild(t, ent(1, "ﬁnance", ModeCaseInsensitive), ent(2, "istanbul", ModeWord), ent(3, "abc", ModeWord))
	text := "Finance İstanbul ＡＢＣ"
	ms := run(t, a, text, Options{})
	if len(ms) != 3 || text[ms[0].Start:ms[0].End] != "Finance" || text[ms[1].Start:ms[1].End] != "İstanbul" || text[ms[2].Start:ms[2].End] != "ＡＢＣ" {
		t.Fatalf("%+v", ms)
	}
}

func TestTieBreaks(t *testing.T) {
	cust, team := ent(1, "term", ModeWord), ent(2, "term", ModeWord)
	cust.Scope, team.Scope = ScopeCustomer, ScopeTeam
	eq(t, "scope", got(mustBuild(t, team, ent(3, "term", ModeWord), cust), "a term", Options{}), []string{"term#1"})
	eq(t, "mode", got(mustBuild(t, ent(1, "term", ModeCaseInsensitive), ent(2, "term", ModeWord), ent(3, "term", ModeExact)), "term", Options{}), []string{"term#3"})
	lo, hi := ent(1, "term", ModeWord), ent(2, "term", ModeWord)
	lo.Priority, hi.Priority = 5, 9
	eq(t, "priority", got(mustBuild(t, hi, lo), "term", Options{}), []string{"term#1"})
	eq(t, "id", got(mustBuild(t, ent(7, "term", ModeWord), ent(4, "term", ModeWord)), "term", Options{}), []string{"term#4"})
}

func TestBlockedAndExcluded(t *testing.T) {
	a := mustBuild(t, ent(1, "alpha", ModeCaseInsensitive), ent(2, "alp", ModeCaseInsensitive))
	text := "alpha alpha"
	eq(t, "blocked", got(a, text, Options{Blocked: []Span{{Start: 0, End: 3}}}), []string{"alpha#1"})
	eq(t, "excluded", got(a, text, Options{Excluded: map[uuid.UUID]struct{}{eid(1): {}}}), []string{"alp#2", "alp#2"})
}

func TestRegexEntries(t *testing.T) {
	a := mustBuild(t, ent(1, "ab|abc", ModeRegex), ent(2, "ab", ModeWord), ent(3, `\b[A-Z]{2}-\d+`, ModeRegex))
	eq(t, "regex", got(a, "abc ab ISSUE-12 PM-7", Options{}), []string{"abc#1", "ab#2", "PM-7#3"})
}

func TestInvalidUTF8NoPanic(t *testing.T) {
	a := mustBuild(t, ent(1, "bc", ModeCaseInsensitive), ent(2, "b.", ModeRegex))
	text := "a\xffbc\xfe"
	for _, m := range run(t, a, text, Options{}) {
		if m.Start < 0 || m.End > len(text) || m.Start >= m.End {
			t.Fatalf("bad span %+v", m)
		}
	}
	if len(run(t, a, "", Options{})) != 0 {
		t.Fatal("empty text")
	}
}

func TestBuildRejects(t *testing.T) {
	for name, e := range map[string]Entry{"empty": ent(1, "  ", ModeWord), "mode": ent(1, "x", Mode(9)), "re": ent(1, "(", ModeRegex)} {
		if _, err := Build([]Entry{e}); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestRegexExcludedAndEmptyMatchesDropped(t *testing.T) {
	a := mustBuild(t, ent(1, `a*`, ModeRegex), ent(2, `b+`, ModeRegex))
	eq(t, "empty dropped", got(a, "xaay", Options{}), []string{"aa#1"})
	eq(t, "excluded", got(a, "abb", Options{Excluded: map[uuid.UUID]struct{}{eid(2): {}}}), []string{"a#1"})
}
