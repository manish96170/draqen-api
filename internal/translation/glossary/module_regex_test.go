package glossary

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

type stepClock struct{ t time.Time }

func (c *stepClock) Now() time.Time { c.t = c.t.Add(BudgetDuration + time.Millisecond); return c.t }

type frozen struct{}

func (frozen) Now() time.Time { return time.Unix(0, 0) }

func TestValidateRegex(t *testing.T) {
	ok := []string{`\bPM-\d+\b`, `colou?r`, `(a|b)+c`, `日本語+`, `(a+)+$`, `(a*)*b`}
	for _, p := range ok {
		if err := ValidateRegex(p, frozen{}); err != nil {
			t.Errorf("%q rejected: %v", p, err)
		}
	}
	bad := map[string]string{
		"empty": ``, "syntax": `(`, "lookahead": `a(?=b)`, "backref": `(a)\1`,
		"matches empty": `a*`, "zero width": `\b`, "anchor": `^`, "only empty": `^$`,
		"too long":   strings.Repeat("a", MaxRegexRunes+1),
		"too nested": `((((((((((a{1000}){1000}){1000}){1000}){1000})))))))`,
	}
	for name, p := range bad {
		err := ValidateRegex(p, frozen{})
		if !errors.Is(err, ErrRegexInvalid) {
			t.Errorf("%s: %q gave %v", name, p, err)
		}
	}
}

func TestRegexLengthBoundary(t *testing.T) {
	if err := ValidateRegex(strings.Repeat("a", MaxRegexRunes), nil); err != nil {
		t.Fatalf("200 runes must pass: %v", err)
	}
	if err := ValidateRegex(strings.Repeat("日", MaxRegexRunes+1), nil); err == nil {
		t.Fatal("201 runes must fail")
	}
}

func TestRegexBudgetUsesClock(t *testing.T) {
	if err := ValidateRegex(`colou?r`, &stepClock{}); !errors.Is(err, ErrRegexInvalid) || !strings.Contains(err.Error(), "budget") {
		t.Fatalf("slow clock not rejected: %v", err)
	}
	if err := ValidateRegex(`colou?r`, nil); err != nil {
		t.Fatal(err)
	}
}

func TestRegexCountLimit(t *testing.T) {
	var es []Entry
	for i := 0; i <= MaxRegexEntries; i++ {
		es = append(es, ent(i, fmt.Sprintf("a+b%d", i), ModeRegex))
	}
	if _, err := Build(es[:MaxRegexEntries]); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(es); !errors.Is(err, ErrTooManyRegexp) {
		t.Fatalf("got %v", err)
	}
}

// Go's regexp is linear by construction and has no step counter to read, so this keeps a wall-clock cut-off: 20 s is
// over 70x the observed time (10 ms, 280 ms with -race), enough to separate "linear" from "exponential" under any load.
func TestRegexNoBlowupOnHugeInput(t *testing.T) {
	a := mustBuild(t, ent(1, `(a+)+$`, ModeRegex), ent(2, `(x+x+)+y`, ModeRegex))
	text := strings.Repeat("a", 200_000) + "!"
	start := time.Now()
	run(t, a, text, Options{})
	if d := time.Since(start); d > 20*time.Second {
		t.Fatalf("linear-time regex took %s", d)
	}
}
