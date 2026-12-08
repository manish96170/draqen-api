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
	p.onLookup = func() { fc.Advance(24 * time.Millisecond) }
	tpl := mustParse(t, `{{issue.key}}`)
	for i := 0; i < 2; i++ {
		if _, err := tpl.Eval(env, SinkText); err != nil {
			t.Fatalf("eval %d starts at %d ms: %v", i, 24*i, err)
		}
	}
	if _, err := tpl.Eval(env, SinkText); codeOf(err) != CodeBudget {
		t.Fatalf("the third eval spends the rest of the shared budget: %v", err)
	}
}

// One expression with eight filters costs nine steps: one for the expression and one per filter. The test counts
// steps on the budget and probes the step cap at its exact boundary, so it does not depend on how long the
// evaluation takes in real time.
func TestFilterWorkIsCharged(t *testing.T) {
	const src = `{{issue.key|trim|trim|trim|trim|trim|trim|trim|trim}}`
	const cost = 9
	env, _, _ := newEnv(t)
	if _, err := mustParse(t, src).Eval(env, SinkText); err != nil {
		t.Fatal(err)
	}
	if env.Budget.steps != cost {
		t.Fatalf("one expression with 8 filters must charge %d steps, charged %d", cost, env.Budget.steps)
	}
	fits, _, _ := newEnv(t)
	fits.Budget.steps = MaxSteps - cost
	if _, err := mustParse(t, src).Eval(fits, SinkText); err != nil {
		t.Fatalf("%d steps left must be enough: %v", cost, err)
	}
	over, _, _ := newEnv(t)
	over.Budget.steps = MaxSteps - cost + 1
	if _, err := mustParse(t, src).Eval(over, SinkText); codeOf(err) != CodeBudget {
		t.Fatalf("%d steps left must stop the filter chain: %v", cost-1, err)
	}
}
