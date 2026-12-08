package glossary

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

func TestTranslateSegmentWholeTermSkipsProvider(t *testing.T) {
	a := mustBuild(t, ent(1, "how are you", ModeCaseInsensitive))
	rs := Rules{eid(1): repl("es", "¿cómo estás?")}
	for _, m := range modes {
		f := &fake{fn: identity}
		o := run1(t, f, input(plainBlock(t, "How are you", m), a, rs, m))
		if o.Text != "¿cómo estás?" || !o.Skipped || o.Calls != 0 || len(f.texts) != 0 || o.Failed {
			t.Fatalf("mode %d: %+v", m, o)
		}
	}
	f := &fake{fn: identity}
	o := run1(t, f, input(plainBlock(t, "  1234  ", segment.Plain), nil, nil, segment.Plain))
	if o.Skipped || o.Calls != 1 {
		t.Fatalf("digits are text: %+v", o)
	}
}

func TestTranslateSegmentXMLRetry(t *testing.T) {
	in, _ := driverFixture(t, segment.XML)
	f := &fake{fn: func(n int, s string, _ Request) (string, error) {
		if n == 1 {
			return strings.Replace(s, `<x id="p1"/>`, "", 1), nil
		}
		return s, nil
	}}
	o := run1(t, f, in)
	if o.Failed || !f.reqs[1].PerRun || o.Calls < 3 {
		t.Fatalf("%+v", o)
	}
	if err := segment.Validate(in.Block, segment.XML, o.Text); err != nil || !strings.Contains(o.Text, `<x id="p1"/>`) {
		t.Fatalf("%q %v", o.Text, err)
	}
}

func TestTranslateSegmentPerRunKeepsSpacingAndTerms(t *testing.T) {
	in, _ := driverFixture(t, segment.Plain)
	f := &fake{fn: func(n int, s string, _ Request) (string, error) {
		if n == 1 {
			return strings.Replace(s, "⟦p1⟧", "", 1), nil
		}
		return strings.ReplaceAll(s, "Open the", "Abra el"), nil
	}}
	o := run1(t, f, in)
	if o.Failed || o.Text != "Abra el ⟦r0⟧cartera now⟦/r0⟧ and see ⟦p1⟧ about Draqen." {
		t.Fatalf("%+v", o)
	}
}

func TestTranslateSegmentRunPieceLimit(t *testing.T) {
	var sb strings.Builder
	atoms := map[int]segment.Held{}
	for i := 0; i <= MaxRunPieces; i++ {
		atoms[i] = segment.Held{Text: "x"}
		sb.WriteString("w" + "⟦p" + strconv.Itoa(i) + "⟧")
	}
	b := segment.Block{Source: sb.String(), Atoms: atoms, Runs: map[int]segment.Run{}, NextID: len(atoms), Translatable: true}
	f := &fake{fn: func(_ int, s string, _ Request) (string, error) { return s[:len(s)-9], nil }}
	o := run1(t, f, input(b, nil, nil, segment.Plain))
	if !o.Failed || o.Reason != ReasonRunLimit || o.Calls != 1 {
		t.Fatalf("%+v", o)
	}
}

func TestTranslateSegmentBadBlockFails(t *testing.T) {
	b := segment.Block{Source: "hello ⟦p1⟧", Translatable: true}
	f := &fake{fn: identity}
	o := run1(t, f, input(b, nil, nil, segment.Plain))
	if !o.Failed || o.Reason != ReasonCollision || len(f.texts) != 0 || o.Text != b.Source {
		t.Fatalf("%+v", o)
	}
	if protectReason(ErrTooManyCandidates) != ReasonTooMany || protectReason(ErrTooManyBlock) != ReasonTooBig {
		t.Fatal("reason mapping")
	}
}

func TestTranslateSegmentDeterministicAndNonASCII(t *testing.T) {
	a := mustBuild(t, ent(1, "東京", ModeWord), ent(2, "كلمة", ModeWord), ent(3, "café", ModeWord))
	rs := Rules{eid(1): repl("es", "Tokio"), eid(2): repl("es", "palabra")}
	b := plainBlock(t, "東京の café — كلمة 🙂 e\u0301", segment.Plain)
	var first Outcome
	for i := 0; i < 3; i++ {
		o := run1(t, &fake{fn: identity}, input(b, a, rs, segment.Plain))
		if i == 0 {
			first = o
		} else if o.Text != first.Text || len(o.Applied) != len(first.Applied) {
			t.Fatalf("not deterministic: %+v %+v", o, first)
		}
	}
	if first.Text != "Tokioの café — palabra 🙂 e\u0301" || len(first.Applied) != 3 {
		t.Fatalf("%+v", first)
	}
}

func TestContextCancelDuringPerRun(t *testing.T) {
	in, _ := driverFixture(t, segment.Plain)
	ctx, cancel := context.WithCancel(context.Background())
	f := &fake{fn: func(n int, s string, _ Request) (string, error) {
		if n == 1 {
			return "", nil
		}
		cancel()
		return s, nil
	}}
	if _, err := TranslateSegment(ctx, f, in); !errors.Is(err, context.Canceled) || len(f.texts) != 2 {
		t.Fatalf("err %v calls %d", err, len(f.texts))
	}
}
