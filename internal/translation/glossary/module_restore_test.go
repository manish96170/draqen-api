package glossary

import (
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

func restoreFixture(t testing.TB, m segment.Mode) Protected {
	a := mustBuild(t, ent(1, "backlog", ModeWord), ent(2, "Draqen", ModeExact))
	rs := Rules{eid(1): repl("es", "cartera")}
	return protect(t, docBlock(t, bothDoc, m), plan(a, rs, "es", m))
}

// ids returns the token text of the protected string by id, e.g. "g2" -> "⟦g2⟧".
func tokText(m segment.Mode, id string) string {
	s, _ := segment.Render(m, segment.Kind(id[0]), atoiTest(id[1:]))
	return s
}

func atoiTest(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

func TestRestoreDamage(t *testing.T) {
	p := restoreFixture(t, segment.Plain)
	g1, g2 := tokText(segment.Plain, "g2"), tokText(segment.Plain, "g3")
	if !strings.Contains(p.Text, g1) || !strings.Contains(p.Text, g2) {
		t.Fatalf("fixture %q", p.Text)
	}
	cases := []struct {
		name, text, code string
		structural       bool
	}{
		{"missing", strings.Replace(p.Text, g1, "", 1), CodeGlossaryMissing, false},
		{"duplicated", p.Text + g1, CodeGlossaryDuplicated, false},
		{"hallucinated", p.Text + "⟦g99⟧", CodeGlossaryUnknown, false},
		{"closing form", strings.Replace(p.Text, g1, "⟦/g2⟧", 1), CodeGlossaryMalformed, false},
		{"xml form in plain mode", strings.Replace(p.Text, g1, `<x id="g2"/>`, 1), CodeGlossaryMalformed, false},
		{"lost atom", strings.Replace(p.Text, "⟦p1⟧", "", 1), segment.CodeMissing, true},
		{"unknown atom", p.Text + "⟦p77⟧", segment.CodeUnknown, true},
		{"split token", strings.Replace(p.Text, "⟦p1⟧", "⟦p"+g1+"3⟧", 1), segment.CodeMalformed, true},
		{"broken run", strings.Replace(p.Text, "⟦/r0⟧", "", 1), segment.CodeMissing, true},
	}
	for _, c := range cases {
		_, err := Restore(c.text, p)
		var e *Error
		if !errors.As(err, &e) {
			t.Errorf("%s: err %v", c.name, err)
			continue
		}
		found := false
		for _, pr := range e.Problems {
			found = found || pr.Code == c.code
		}
		if !found || e.Structural() != c.structural {
			t.Errorf("%s: problems %+v structural %v", c.name, e.Problems, e.Structural())
		}
	}
}

func TestRestoreToleratesWhitespaceCaseAndMoves(t *testing.T) {
	p := restoreFixture(t, segment.Plain)
	loose := strings.NewReplacer("⟦g2⟧", "⟦ G2 ⟧", "⟦g3⟧", "⟦  g3⟧")
	r, err := Restore(loose.Replace(p.Text), p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Text, "cartera") || strings.Contains(r.Text, "g2") {
		t.Fatalf("got %q", r.Text)
	}
	moved := tokText(segment.Plain, "g3") + " " + strings.Replace(p.Text, tokText(segment.Plain, "g3"), "", 1)
	if _, err := Restore(moved, p); err != nil {
		t.Fatalf("a moved glossary token must be accepted: %v", err)
	}
}

func TestRestoreXMLMode(t *testing.T) {
	p := restoreFixture(t, segment.XML)
	r, err := Restore(p.Text, p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Text, "cartera") || strings.Contains(r.Text, `id="g`) {
		t.Fatalf("got %q", r.Text)
	}
	if _, err := Restore(strings.Replace(p.Text, `<x id="g2"/>`, "⟦g2⟧", 1), p); err == nil {
		t.Fatal("plain form in XML mode must fail")
	}
	if _, err := Restore(p.Text+strings.Repeat("⟦p1⟧", 1), p); err == nil {
		t.Fatal("foreign form must fail")
	}
}

func TestRestoreJoinedReplacementIsCaught(t *testing.T) {
	a := mustBuild(t, ent(1, "x", ModeCaseInsensitive))
	rs := Rules{eid(1): repl("es", " />")}
	b := plainBlock(t, "a x b https://e.example/x", segment.Plain)
	p := protect(t, b, plan(a, rs, "es", segment.Plain))
	if p.Text != "a ⟦g1⟧ b ⟦p0⟧" {
		t.Fatalf("fixture %q", p.Text)
	}
	hostile := `<x id="p0"` + "⟦g1⟧ ⟦p0⟧"
	if _, err := Restore(hostile, p); err == nil {
		t.Fatalf("a replacement that completes a half token must fail (%q)", hostile)
	}
}

func TestRestoreScanLimit(t *testing.T) {
	p := protect(t, plainBlock(t, "hello", segment.Plain), plan(nil, nil, "es", segment.Plain))
	_, err := Restore(strings.Repeat("a", segment.MaxScanBytes+1), p)
	var e *Error
	if !errors.As(err, &e) || e.Code() != CodeScanLimit {
		t.Fatalf("err %v", err)
	}
}

func TestSafeReplacement(t *testing.T) {
	for s, want := range map[string]bool{"ok": true, "東京": true, "⟦p1⟧": false, "a⟧": false, `<x id="p1"/>`: false,
		"</r>": false, "bad\xff": false, "<b>": true} {
		if safeReplacement(s) != want {
			t.Errorf("safeReplacement(%q) != %v", s, want)
		}
	}
}
