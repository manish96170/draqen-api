package usage

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Rule ties the metrics of one catalogue resource to its entitlement key (the limit events of 06 13.7). Dimension is always "" (the plan total).
type Rule struct {
	Resource string
	Key      string
	Metrics  []string
	Behavior string // RULE-11
	Gauge    bool   // gauges have no period reset; their events clear when the limit rises, not at rollover
}

// DefaultRules mirrors the rules of the platform meter. Only keys registered in the entitlement matrix belong here.
var DefaultRules = []Rule{
	{"rule_runs", "rules.runs_per_month", []string{"rule_evaluations"}, BehaviorPaused, false},
	{"translation_chars", "translation.chars_per_month", []string{"translation_chars"}, BehaviorBlocked, false},
	{"ai_tokens", "ai.tokens_per_month", []string{"ai_tokens_in", "ai_tokens_out"}, BehaviorBlocked, false},
	{"storage_bytes", "storage.bytes", []string{"storage_bytes"}, BehaviorBlocked, true},
	{"seats", "members.max", []string{"seats_active"}, BehaviorBlocked, true},
	{"issues", "issues.max", []string{"issues_active"}, BehaviorBlocked, true},
	{"teams", "teams.max", []string{"teams_active"}, BehaviorBlocked, true},
	{"api_requests", "api.rate_multiplier", []string{"api_requests"}, BehaviorThrottled, false},
	{"exports", "export.max_bytes", []string{"export_bytes"}, BehaviorBlocked, false},
	{"webhooks", "webhooks.max_count", []string{"webhook_deliveries"}, BehaviorInformational, false},
}

var steps = [...]struct {
	kind string
	pct  int64
}{{KindWarning80, 80}, {KindWarning95, 95}, {KindLimitReached, 100}}

// reached reports used >= ceil(limit*pct/100) without overflow; a zero usage never crosses.
func reached(used, limit, pct int64) bool {
	return used > 0 && used >= limit/100*pct+(limit%100*pct+99)/100
}

type tkey struct {
	ws     uuid.UUID
	res    string
	period time.Time
	kind   string
}

// thresholds remembers delivered crossings (bounded; a reset only causes an idempotent repeat at the store) and failed ones to retry.
type thresholds struct {
	e      *Engine
	mu     sync.Mutex
	done   map[tkey]struct{}
	failed map[tkey]Crossing
}

func newThresholds(e *Engine) *thresholds {
	return &thresholds{e: e, done: map[tkey]struct{}{}, failed: map[tkey]Crossing{}}
}

func (e *Engine) ruleFor(metric string) (Rule, bool) {
	for _, r := range e.d.Rules {
		if slices.Contains(r.Metrics, metric) {
			return r, true
		}
	}
	return Rule{}, false
}

// limitFor reads the limit of a rule: unlimited or non-positive yields ok=false (nothing to cross).
func (e *Engine) limitFor(ctx context.Context, ws uuid.UUID, r Rule) (limit int64, ok bool, err error) {
	l, err := e.d.Limits.Limit(ctx, ws, r.Key)
	if err != nil {
		e.count(ctx, "usage_limit_unreadable", 1)
		return 0, false, err
	}
	return l.Value, !l.Unlimited && l.Value > 0, nil
}

func (e *Engine) used(ctx context.Context, ws uuid.UUID, period time.Time, r Rule) (int64, error) {
	var used int64
	for _, m := range r.Metrics {
		v, err := e.total(ctx, ws, period, m, "")
		if err != nil {
			return 0, err
		}
		used = satAdd(used, v)
	}
	return used, nil
}

// evaluate records every step reached by used (flush path: own transaction in the store).
func (t *thresholds) evaluate(ctx context.Context, ws uuid.UUID, period time.Time, r Rule, used, limit int64) {
	for _, s := range steps {
		if reached(used, limit, s.pct) {
			t.send(ctx, crossingOf(ws, period, r, s.kind, used, limit))
		}
	}
}

func crossingOf(ws uuid.UUID, period time.Time, r Rule, kind string, used, limit int64) Crossing {
	return Crossing{Workspace: ws, Resource: r.Resource, Key: r.Key, Period: period, Kind: kind, Used: used, Limit: limit, Behavior: r.Behavior}
}

// evaluateTx records the steps in the caller's transaction. Nothing is remembered locally: a rollback must be able to record them again.
func (t *thresholds) evaluateTx(ctx context.Context, tx pgx.Tx, ws uuid.UUID, period time.Time, r Rule, used, limit int64) error {
	for _, s := range steps {
		if reached(used, limit, s.pct) {
			if _, err := t.e.d.Crossings.Record(ctx, tx, crossingOf(ws, period, r, s.kind, used, limit)); err != nil {
				return err
			}
		}
	}
	return nil
}

// send claims one crossing. The store's Record is the atomic claim (unique key, true only for the inserter), so any number of concurrent
// flushers, processes included, produce one event; the local done set only saves round trips.
func (t *thresholds) send(ctx context.Context, c Crossing) {
	k := tkey{c.Workspace, c.Resource, c.Period, c.Kind}
	t.mu.Lock()
	_, seen := t.done[k]
	t.mu.Unlock()
	if seen {
		return
	}
	_, err := t.e.d.Crossings.Record(ctx, nil, c)
	t.mu.Lock()
	defer t.mu.Unlock()
	if err != nil {
		if len(t.failed) < t.e.cfg.MaxKeys {
			t.failed[k] = c
		}
		t.e.count(ctx, "usage_threshold_failed", 1)
		return
	}
	if len(t.done) >= t.e.cfg.MaxKeys {
		t.done = map[tkey]struct{}{}
	}
	t.done[k] = struct{}{}
	delete(t.failed, k)
}

// retry resends crossings whose record failed, outside any caller transaction.
func (t *thresholds) retry(ctx context.Context) {
	t.mu.Lock()
	pending := make([]Crossing, 0, len(t.failed))
	for _, c := range t.failed {
		pending = append(pending, c)
	}
	t.mu.Unlock()
	for _, c := range pending {
		t.send(ctx, c)
	}
}

// forget drops the delivered marks of one period (rollover): a new period starts with no memory.
func (t *thresholds) forget(before time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for k := range t.done {
		if k.period.Before(before) {
			delete(t.done, k)
		}
	}
	for k := range t.failed {
		if k.period.Before(before) {
			delete(t.failed, k)
		}
	}
}
