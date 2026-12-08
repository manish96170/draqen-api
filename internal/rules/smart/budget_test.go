package smart

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func TestLimitsAreTheSpecifiedOnes(t *testing.T) {
	if TimeBudget != 50*time.Millisecond || MaxExprs != 100 || MaxTemplateBytes != 8192 || MaxOutputBytes != 65536 {
		t.Fatal("RULE-23 and RULE-9 limits changed: 50 ms, 100 expressions, 8 KB template, 64 KB output")
	}
	if MaxSteps > 100000 || MaxFilters != 8 {
		t.Fatal("step cap or filter chain limit raised")
	}
}

func TestBudgetBoundary(t *testing.T) {
	fc := clock.Fake(t0)
	b := NewBudget(fc)
	fc.Advance(TimeBudget)
	if err := b.Step(); err != nil {
		t.Fatalf("exactly 50 ms is inside the budget: %v", err)
	}
	fc.Advance(time.Nanosecond)
	if err := b.Step(); codeOf(err) != CodeBudget {
		t.Fatalf("50 ms and 1 ns is outside the budget: %v", err)
	}
}

func TestBudgetStepCap(t *testing.T) {
	b := NewBudget(clock.Fake(t0))
	for i := 0; i < MaxSteps; i++ {
		if err := b.Step(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	if err := b.Step(); codeOf(err) != CodeBudget {
		t.Fatalf("step %d must fail: %v", MaxSteps+1, err)
	}
}

func TestSlowProviderExhaustsBudget(t *testing.T) {
	env, fc, p := newEnv(t)
	p.onLookup = func() { fc.Advance(30 * time.Millisecond) }
	_, err := mustParse(t, `{{issue.key}}{{issue.key}}{{issue.key}}`).Eval(env, SinkText)
	if codeOf(err) != CodeBudget || p.calls != 2 {
		t.Fatalf("the third expression starts at 60 ms and must stop before its lookup: %v calls=%d", err, p.calls)
	}
}

func TestBudgetIsSharedAcrossTemplates(t *testing.T) {
	env, fc, p := newEnv(t)
	p.onLookup = func() { fc.Advance(20 * time.Millisecond) }
	tpl := mustParse(t, `{{issue.key}}`)
	for i := 0; i < 3; i++ {
		if _, err := tpl.Eval(env, SinkText); err != nil {
			t.Fatalf("eval %d starts at %d ms: %v", i, 20*i, err)
		}
	}
	if _, err := tpl.Eval(env, SinkText); codeOf(err) != CodeBudget {
		t.Fatalf("the fourth eval starts at 60 ms of the shared budget: %v", err)
	}
}

func TestFilterWorkIsCharged(t *testing.T) {
	env, _, _ := newEnv(t)
	tpl := mustParse(t, repeat(`{{issue.key|trim|trim|trim|trim|trim|trim|trim|trim}}`, 100))
	n := 0
	for ; n < 1000; n++ {
		if _, err := tpl.Eval(env, SinkText); err != nil {
			if codeOf(err) != CodeBudget {
				t.Fatal(err)
			}
			break
		}
	}
	if n < 100 || n > 125 {
		t.Fatalf("expected the step cap to stop after about %d evaluations, stopped after %d", MaxSteps/900, n)
	}
}
