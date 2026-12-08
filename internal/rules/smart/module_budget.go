package smart

import (
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// Budget is the evaluation budget of one rule run (F18 RULE-23): 50 ms in total and a step cap. Share one Budget
// across every template of the run. It is not safe for concurrent use.
type Budget struct {
	clk      clock.Clock
	deadline time.Time
	steps    int
}

// NewBudget starts the 50 ms window now, read from the given clock.
func NewBudget(c clock.Clock) *Budget {
	return &Budget{clk: c, deadline: c.Now().Add(TimeBudget)}
}

// Step charges one unit of work and fails when the window or the step cap is exceeded. Reaching the deadline
// exactly is still inside the budget.
func (b *Budget) Step() error {
	if b.steps++; b.steps > MaxSteps {
		return errAt(CodeBudget, 0, "more than %d evaluation steps", MaxSteps)
	}
	return b.Check()
}

// Check fails when the window is over, without charging a step. The evaluator calls it after every lookup and
// every filter, so work that overshot is noticed as soon as control returns.
func (b *Budget) Check() error {
	if b.clk.Now().After(b.deadline) {
		return errAt(CodeBudget, 0, "evaluation budget of %s exceeded", TimeBudget)
	}
	return nil
}

// Remaining is the time left in the window (zero or negative when it is over).
func (b *Budget) Remaining() time.Duration { return b.deadline.Sub(b.clk.Now()) }
