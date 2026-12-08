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
	b.steps++
	if b.steps > MaxSteps {
		return errAt(CodeBudget, 0, "more than %d evaluation steps", MaxSteps)
	}
	if b.clk.Now().After(b.deadline) {
		return errAt(CodeBudget, 0, "evaluation budget of %s exceeded", TimeBudget)
	}
	return nil
}
