package usage

import (
	"context"
	"time"
)

// Rollover is the daily usage.rollover job (tick-daily, F25 8.3). For every counter resource whose PREVIOUS period recorded limit_reached it
// emits limit_cleared (once: the same idempotent claim as a crossing) and resumes the plan_limit rule pauses. New month rows start at 0, so
// nothing is deleted. Gauges have no period and clear when the limit rises (ClearIfBelow), not here. A failed item is retried by the next run.
func (e *Engine) Rollover(ctx context.Context) error {
	now := monthStart(e.d.Clock.Now())
	prev := now.AddDate(0, -1, 0)
	reached, err := e.d.Crossings.Reached(ctx, prev)
	if err != nil {
		return err
	}
	var first error
	for _, c := range reached {
		r, ok := e.ruleByResource(c.Resource)
		if !ok || r.Gauge {
			continue
		}
		if err := e.clear(ctx, c, r, now); err != nil && first == nil {
			first = err
		}
	}
	e.th.forget(prev)
	return first
}

func (e *Engine) clear(ctx context.Context, c Crossing, r Rule, now time.Time) error {
	if e.d.Resumer != nil && r.Behavior == BehaviorPaused {
		if err := e.d.Resumer.ResumePlanLimit(ctx, c.Workspace); err != nil {
			return err
		}
	}
	out := Crossing{Workspace: c.Workspace, Resource: c.Resource, Key: c.Key, Period: now, Kind: KindLimitCleared, Used: 0, Limit: c.Limit, Behavior: c.Behavior}
	if _, err := e.d.Crossings.Record(ctx, nil, out); err != nil {
		return err
	}
	e.count(ctx, "usage_rollover_cleared", 1)
	return nil
}

func (e *Engine) ruleByResource(res string) (Rule, bool) {
	for _, r := range e.d.Rules {
		if r.Resource == res {
			return r, true
		}
	}
	return Rule{}, false
}

// ClearIfBelow emits limit_cleared for a resource whose limit was raised above current usage (plan change or override, RULE-10), once per
// period. It is a no-op while usage is still at or above the limit.
func (e *Engine) ClearIfBelow(ctx context.Context, c Crossing) error {
	r, ok := e.ruleByResource(c.Resource)
	if !ok {
		return ErrNoLimitRule
	}
	limit, limited, err := e.limitFor(ctx, c.Workspace, r)
	if err != nil {
		return err
	}
	used, err := e.used(ctx, c.Workspace, c.Period, r)
	if err != nil {
		return err
	}
	if limited && used >= limit {
		return nil
	}
	if e.d.Resumer != nil && r.Behavior == BehaviorPaused {
		if err := e.d.Resumer.ResumePlanLimit(ctx, c.Workspace); err != nil {
			return err
		}
	}
	c.Kind, c.Used, c.Limit = KindLimitCleared, used, limit
	_, err = e.d.Crossings.Record(ctx, nil, c)
	return err
}
