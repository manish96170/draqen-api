package filter

import (
	"math/rand"
	"strings"
	"testing"
)

// P1: Normalize(Parse(Print(a))) == Normalize(a), and every valid generated document is printable (shapes in knownUnprintable are
// not generated). Documents of the U02 generator include shapes without a text form; Print must refuse them rather than print a different filter.
func TestQLPrintNeverChangesMeaning(t *testing.T) {
	printed := 0
	for seed := int64(1); seed <= 2000; seed++ {
		a := gen{rand.New(rand.NewSource(seed))}.filter(0)
		text, err := Print(EntityIssue, a, PrintOpts{})
		if err != nil {
			continue
		}
		printed++
		if back := Parse(EntityIssue, text, ParseOpts{}); len(back.Diagnostics) > 0 || string(Canonical(back.AST)) != string(Canonical(Normalize(a))) {
			t.Fatalf("seed %d: %q changes the filter", seed, text)
		}
	}
	if printed == 0 {
		t.Fatal("nothing printed")
	}
}

func TestQLRoundTripProperty(t *testing.T) {
	valid, overs := 0, 0
	const n = 6000
	for seed := int64(1); seed <= n; seed++ {
		g := qgen{rand.New(rand.NewSource(seed))}
		a := g.filter(0)
		if _, probs := Validate(Ctx{MemberType: "internal"}, EntityIssue, a); len(probs) > 0 {
			continue // over a limit (EXISTS, depth): not a document the property is about
		}
		valid++
		text, err := Print(EntityIssue, a, PrintOpts{})
		if err != nil {
			if overLimits(a) {
				overs++
				continue
			}
			t.Fatalf("seed %d: valid document is not printable: %s", seed, Canonical(Normalize(a)))
		}
		back := Parse(EntityIssue, text, ParseOpts{})
		if len(back.Diagnostics) > 0 || string(Canonical(back.AST)) != string(Canonical(Normalize(a))) {
			t.Fatalf("seed %d: %q parses to %s (%v), want %s", seed, text, Canonical(back.AST), back.Diagnostics, Canonical(Normalize(a)))
		}
		again, err := Print(EntityIssue, back.AST, PrintOpts{})
		if err != nil || again != text {
			t.Fatalf("seed %d: P2 broken: %q then %q (%v)", seed, text, again, err)
		}
	}
	if overs > valid/5 {
		t.Fatalf("%d of %d documents are over the text limits: the generator is too big", overs, valid)
	}
	if valid < n/2 {
		t.Fatalf("only %d of %d generated documents are valid", valid, n)
	}
}

// P2 on text: Print(Parse(t)) is a fixed point of Parse then Print.
func TestQLCanonicalTextIsIdempotent(t *testing.T) {
	for _, q := range qlCorpus {
		r := Parse(EntityIssue, q, ParseOpts{})
		if len(r.Diagnostics) > 0 {
			continue
		}
		p1, err := Print(EntityIssue, r.AST, PrintOpts{})
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		p2, err := Print(EntityIssue, Parse(EntityIssue, p1, ParseOpts{}).AST, PrintOpts{})
		if err != nil || p1 != p2 {
			t.Errorf("%q: %q then %q (%v)", q, p1, p2, err)
		}
	}
}

func TestQLPrintRefusesWhatCannotRoundTrip(t *testing.T) {
	for name, a := range map[string]AST{
		"title contains":     {"title": map[string]any{"contains": "x"}},
		"empty in":           {"priority": map[string]any{"in": []any{}}},
		"bad field":          {"nope": map[string]any{"eq": 1.0}},
		"comparator + some":  {"assignee": map[string]any{"eq": "me", "some": map[string]any{"id": map[string]any{"eq": "x"}}}},
		"not an object":      {"priority": 3.0},
		"empty or":           {"or": []any{}},
		"or with one branch": {"or": []any{map[string]any{"priority": map[string]any{"eq": 1.0}}, map[string]any{}}},
	} {
		if text, err := Print(EntityIssue, a, PrintOpts{}); err == nil {
			// a printable result must still round-trip
			if back := Parse(EntityIssue, text, ParseOpts{}); string(Canonical(back.AST)) != string(Canonical(Normalize(a))) {
				t.Errorf("%s: printed %q which does not round trip", name, text)
			}
		}
	}
	if _, err := Print("nope", AST{}, PrintOpts{}); err != ErrNotPrintable {
		t.Errorf("unknown entity: %v", err)
	}
}

// overLimits reports a valid document whose text does not fit F07 8.4.1 (8192 bytes, 50 terms, 6 levels): P1 does not cover it
// (owner Option A, B89-GRAMP1SIZE1). The unlimited text is parsed back and only a limit diagnostic may remain.
func overLimits(a AST) bool {
	pr := printer{bare: false, e: EntityIssue}
	ts, ok := pr.object(qscope{fields: Registry(EntityIssue), custom: true}, Normalize(a), 0)
	if !ok {
		return false
	}
	text := strings.Join(ts, " ")
	if len(text) > MaxQueryLength {
		return true
	}
	for _, d := range Parse(EntityIssue, text, ParseOpts{}).Diagnostics {
		if d.Code == QLTooComplex || d.Code == QLTooDeep {
			return true
		}
	}
	return false
}
