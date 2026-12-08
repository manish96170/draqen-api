package glossary

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

func driverFixture(t *testing.T, m segment.Mode) (Input, *Automaton) {
	a := mustBuild(t, ent(1, "backlog", ModeWord), ent(2, "Draqen", ModeExact))
	rs := Rules{eid(1): repl("es", "cartera")}
	return input(docBlock(t, bothDoc, m), a, rs, m), a
}

func run1(t *testing.T, f *fake, in Input) Outcome {
	t.Helper()
	o, err := TranslateSegment(context.Background(), f, in)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestTranslateSegmentIdentity(t *testing.T) {
	for _, m := range modes {
		in, _ := driverFixture(t, m)
		f := &fake{fn: identity}
		o := run1(t, f, in)
		if o.Failed || o.Calls != 1 || !o.GlossaryApplied || len(o.Applied) != 2 || !strings.Contains(o.Text, "cartera") {
			t.Fatalf("mode %d: %+v", m, o)
		}
		if err := segment.Validate(in.Block, m, o.Text); err != nil {
			t.Fatalf("outcome text must rebuild: %v", err)
		}
	}
}

func TestTranslateSegmentDroppedGlossaryRetry(t *testing.T) {
	for _, damage := range []string{"drop", "duplicate", "hallucinate"} {
		in, _ := driverFixture(t, segment.Plain)
		f := &fake{fn: func(n int, text string, _ Request) (string, error) {
			if n > 1 {
				return text, nil
			}
			switch damage {
			case "drop":
				return strings.Replace(text, "⟦g3⟧", "", 1), nil
			case "duplicate":
				return text + " ⟦g3⟧", nil
			}
			return text + " ⟦g42⟧", nil
		}}
		o := run1(t, f, in)
		if o.Failed || o.Calls != 2 || f.reqs[1].Attempt != 1 || f.reqs[1].PerRun {
			t.Fatalf("%s: %+v", damage, o)
		}
		if damage == "hallucinate" {
			if !o.GlossaryApplied {
				t.Errorf("a hallucinated token drops no entry")
			}
			continue
		}
		last := o.Applied[len(o.Applied)-1]
		if o.GlossaryApplied || last.Status != StatusDroppedRetry || last.Source != "Draqen" || strings.Contains(f.texts[1], "g3") {
			t.Errorf("%s: %+v retry text %q", damage, o, f.texts[1])
		}
		if !strings.Contains(o.Text, "Draqen") || !strings.Contains(o.Text, "cartera") {
			t.Errorf("%s: kept term must stay literal, the other applied: %q", damage, o.Text)
		}
	}
}

func TestTranslateSegmentStructuralRetryPerRun(t *testing.T) {
	in, _ := driverFixture(t, segment.Plain)
	damage := map[string]func(string) string{
		"drop atom":   func(s string) string { return strings.Replace(s, "⟦p1⟧", "", 1) },
		"drop close":  func(s string) string { return strings.Replace(s, "⟦/r0⟧", "", 1) },
		"swap marker": func(s string) string { return strings.Replace(s, "⟦r0⟧", "⟦/r0⟧", 1) },
	}
	for name, d := range damage {
		f := &fake{fn: func(n int, text string, _ Request) (string, error) {
			if n == 1 {
				return d(text), nil
			}
			return strings.ToUpper(text), nil
		}}
		o := run1(t, f, in)
		if o.Failed || !f.reqs[1].PerRun || o.Calls != len(f.texts) || o.Calls < 3 {
			t.Fatalf("%s: %+v texts %q", name, o, f.texts)
		}
		for _, s := range f.texts[1:] {
			if strings.Contains(s, "⟦p") || strings.Contains(s, "⟦r") || strings.TrimSpace(s) != s {
				t.Errorf("%s: a piece must hold no p or r token and no edge space: %q", name, s)
			}
		}
		if err := segment.Validate(in.Block, segment.Plain, o.Text); err != nil || !strings.Contains(o.Text, "⟦p1⟧") {
			t.Errorf("%s: %q %v", name, o.Text, err)
		}
	}
}

func TestTranslateSegmentFailsAfterRetry(t *testing.T) {
	in, _ := driverFixture(t, segment.Plain)
	bad := []func(int, string, Request) (string, error){
		func(_ int, s string, _ Request) (string, error) { return "⟦p9⟧ " + s, nil },
		func(_ int, s string, _ Request) (string, error) { return "⟦p9⟧", nil },
		func(_ int, _ string, _ Request) (string, error) { return "", nil },
		func(_ int, s string, _ Request) (string, error) { return strings.ToLower(s) + "⟦", nil },
	}
	for i, fn := range bad {
		f := &fake{fn: fn}
		o := run1(t, f, in)
		if !o.Failed || o.Text != in.Block.Source || o.GlossaryApplied || o.Reason == "" || o.Calls > 1+MaxRunPieces || o.Calls < 2 {
			t.Errorf("case %d: %+v", i, o)
		}
		if err := segment.Validate(in.Block, segment.Plain, o.Text); err != nil {
			t.Errorf("case %d: the fallback text must rebuild: %v", i, err)
		}
	}
}

func TestTranslateSegmentAttemptBound(t *testing.T) {
	in, _ := driverFixture(t, segment.Plain)
	f := &fake{fn: func(_ int, s string, _ Request) (string, error) { return s + "⟦p9⟧", nil }}
	o := run1(t, f, in)
	// first call + one call per text piece, stopping at the first damaged piece
	if !o.Failed || o.Calls != 2 || o.Reason != ReasonDamaged {
		t.Fatalf("%+v", o)
	}
}

func TestTranslateSegmentProviderErrorAndContext(t *testing.T) {
	in, _ := driverFixture(t, segment.Plain)
	boom := errors.New("boom")
	f := &fake{fn: func(int, string, Request) (string, error) { return "", boom }}
	_, err := TranslateSegment(context.Background(), f, in)
	if !errors.Is(err, boom) || !errors.Is(err, ErrProvider) || len(f.texts) != 1 {
		t.Fatalf("err %v calls %d", err, len(f.texts))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f = &fake{fn: identity}
	if _, err := TranslateSegment(ctx, f, in); !errors.Is(err, context.Canceled) || len(f.texts) != 0 {
		t.Fatalf("err %v calls %d", err, len(f.texts))
	}
	if _, err := TranslateSegment(context.Background(), nil, in); !errors.Is(err, ErrNoTranslator) {
		t.Fatal(err)
	}
}
