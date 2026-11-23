package usage

import (
	"context"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Rule ties the metrics of one catalogue resource (06 13.7 mapping) to its entitlement key. Dimension is "" (the plan total; provider:<id> rows are a breakdown of it, F24 125).
type Rule struct {
	Resource  string
	Key       string
	Metrics   []string
	Dimension string
}

// DefaultRules lists the limit events of 06 13.7 whose entitlement key is registered in 24.1. UNAPPROVED: the choice of Dimension.
var DefaultRules = []Rule{
	{"rule_runs", "rules.runs_per_month", []string{"rule_evaluations"}, ""},
	{"translation_chars", "translation.chars_per_month", []string{"translation_chars"}, ""},
	{"ai_tokens", "ai.tokens_per_month", []string{"ai_tokens_in", "ai_tokens_out"}, ""},
	{"storage_bytes", "storage.bytes", []string{"storage_bytes"}, ""}, {"seats", "members.max", []string{"seats_active"}, ""},
	{"issues", "issues.max", []string{"issues_active"}, ""}, {"teams", "teams.max", []string{"teams_active"}, ""},
}

// Crossing is one threshold reached in a period. Kind is warning_80, warning_95 or limit_reached (usage_events.kind).
type Crossing struct {
	Workspace   uuid.UUID
	Resource    string
	Period      time.Time
	Kind        string
	Used, Limit int64
}

// IdempotencyKey is the IK of events.md 3.23: usage:{resource}:{period}:{pct}.
func (c Crossing) IdempotencyKey() string {
	return "usage:" + c.Resource + ":" + c.Period.Format("2006-01-02") + ":" + strconv.FormatInt(pct[c.Kind], 10)
}

var pct = map[string]int64{"warning_80": 80, "warning_95": 95, "limit_reached": 100}

var steps = []string{"warning_80", "warning_95", "limit_reached"}

// Notifier records a crossing and emits its event (limit_reached for Kind limit_reached, else limit_warning) in one transaction. It MUST be idempotent on (workspace, metric, period, kind):
// INSERT INTO usage_events ... ON CONFLICT DO NOTHING, emit only when a row was inserted, with Crossing.IdempotencyKey as the event IK.
type Notifier interface {
	Crossed(ctx context.Context, c Crossing) error
}

type tkey struct {
	ws     uuid.UUID
	res    string
	period time.Time
	kind   string
}

// thresholds remembers delivered crossings (bounded, a reset only causes an idempotent repeat) and failed ones to retry.
type thresholds struct {
	m      *Buffered
	mu     sync.Mutex
	done   map[tkey]struct{}
	failed map[tkey]Crossing
	reads  map[tkey]Rule // evaluations whose Total read failed, retried on the next flush
}

func newThresholds(m *Buffered) *thresholds {
	return &thresholds{m: m, done: map[tkey]struct{}{}, failed: map[tkey]Crossing{}, reads: map[tkey]Rule{}}
}

func reached(used, limit, p int64) bool {
	return used > 0 && used >= limit/100*p+(limit%100*p+99)/100 // ceil(limit*p/100) without overflow
}

func (t *thresholds) evaluate(ctx context.Context, rows []Row) {
	did := map[tkey]bool{}
	for _, r := range rows {
		for _, rule := range t.m.d.Rules {
			if k := (tkey{r.Workspace, rule.Resource, r.Period, ""}); slices.Contains(rule.Metrics, r.Metric) && !did[k] {
				did[k] = true
				t.rule(ctx, r.Workspace, r.Period, rule)
			}
		}
	}
	t.retry(ctx)
}

func (t *thresholds) rule(ctx context.Context, ws uuid.UUID, period time.Time, rule Rule) {
	limit, limited := t.m.d.Limits.Limit(ctx, ws, rule.Key)
	if !limited {
		return
	}
	var used int64
	for _, metric := range rule.Metrics {
		v, err := t.m.d.Sink.Total(ctx, ws, period, metric, rule.Dimension)
		if err != nil {
			t.m.count(ctx, "usage_threshold_read_failed", 1)
			t.mu.Lock()
			if len(t.reads) < t.m.d.MaxKeys {
				t.reads[tkey{ws, rule.Resource, period, ""}] = rule
			}
			t.mu.Unlock()
			return
		}
		used = satAdd(used, v)
	}
	for _, kind := range steps {
		if reached(used, limit, pct[kind]) {
			t.send(ctx, Crossing{ws, rule.Resource, period, kind, used, limit})
		}
	}
}

func (t *thresholds) send(ctx context.Context, c Crossing) {
	k := tkey{c.Workspace, c.Resource, c.Period, c.Kind}
	t.mu.Lock()
	_, ok := t.done[k]
	t.mu.Unlock()
	if ok {
		return
	}
	err := t.m.d.Notify.Crossed(ctx, c)
	t.mu.Lock()
	defer t.mu.Unlock()
	if err != nil { // kept for the next flush, which retries without waiting for new usage
		if len(t.failed) < t.m.d.MaxKeys {
			t.failed[k] = c
		}
		t.m.count(ctx, "usage_threshold_failed", 1)
		return
	}
	if len(t.done) >= t.m.d.MaxKeys {
		t.done = map[tkey]struct{}{}
	}
	t.done[k] = struct{}{}
	delete(t.failed, k)
}

func (t *thresholds) retry(ctx context.Context) {
	t.mu.Lock()
	reads := t.reads
	t.reads = map[tkey]Rule{}
	t.mu.Unlock()
	for k, rule := range reads {
		t.rule(ctx, k.ws, k.period, rule)
	}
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
