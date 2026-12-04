package usage_test

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/usage"
)

func kinds(n *notifier) []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	var k []string
	for _, c := range n.sent {
		k = append(k, c.Kind)
	}
	return k
}

func TestThresholdsEmittedOncePerKind(t *testing.T) {
	r := newRig(t, nil)
	steps := []struct {
		add  int64
		want []string
	}{{79, nil}, {1, []string{"warning_80"}}, {15, []string{"warning_80", "warning_95"}}, {5, []string{"warning_80", "warning_95", "limit_reached"}},
		{50, []string{"warning_80", "warning_95", "limit_reached"}}}
	for i, s := range steps {
		r.m.Add(bg, ws, "rule_evaluations", "", s.add)
		r.m.Add(bg, ws, "rule_evaluations", "rule:x", s.add) // per-rule row never counts toward the workspace total
		if err := r.m.Flush(bg); err != nil {
			t.Fatal(err)
		}
		if got := kinds(r.n); len(got) != len(s.want) {
			t.Fatalf("step %d: %v want %v", i, got, s.want)
		}
	}
	c := r.n.sent[2]
	if c.IdempotencyKey() != "usage:rule_runs:2026-11-01:100" || c.Used < 100 || c.Limit != 100 {
		t.Fatalf("crossing: %+v key %s", c, c.IdempotencyKey())
	}
}

func TestThresholdEventSurvivesRetriesAndRestartOnce(t *testing.T) {
	r := newRig(t, nil)
	r.n.fail = 6
	r.m.Add(bg, ws, "rule_evaluations", "", 100)
	_ = r.m.Flush(bg)
	if len(r.n.sent) != 0 {
		t.Fatal("notifier failed, nothing should be recorded yet")
	}
	_ = r.m.Flush(bg) // no new usage: the failed crossings are retried
	if got := kinds(r.n); len(got) != 3 {
		t.Fatalf("after retries: %v", got)
	}
	// a second meter (restart, other instance) re-announces into the same idempotent store: still one event per kind
	r2 := newRig(t, nil)
	r2.n, r2.m = r.n, func() *usage.Buffered {
		m, _ := usage.New(usage.Deps{Sink: r.s, Clock: r.clk, Notify: r.n, Limits: limits{n: map[string]int64{"rules.runs_per_month": 100}}})
		return m
	}()
	r2.m.Add(bg, ws, "rule_evaluations", "", 1)
	_ = r2.m.Flush(bg)
	if got := kinds(r.n); len(got) != 3 {
		t.Fatalf("duplicate events after restart: %v", got)
	}
}

func TestThresholdEdges(t *testing.T) {
	r := newRig(t, func(d *usage.Deps) {
		d.Limits = limits{n: map[string]int64{"members.max": 0, "issues.max": 9223372036854775807}}
	})
	r.m.Gauge(bg, ws, "seats_active", 0)
	r.m.Gauge(bg, ws, "teams_active", 50) // no limit row: unlimited, no events
	_ = r.m.Flush(bg)
	if len(r.n.sent) != 0 {
		t.Fatalf("used 0 or unlimited must not emit: %v", kinds(r.n))
	}
	r.m.Gauge(bg, ws, "seats_active", 1) // limit 0, used 1: reached
	r.m.Gauge(bg, ws, "issues_active", 5)
	_ = r.m.Flush(bg)
	if got := kinds(r.n); len(got) != 3 {
		t.Fatalf("limit 0 must reach all steps once, huge limit none: %v", got)
	}
}

func TestThresholdReadFailureDoesNotAbortFlush(t *testing.T) {
	r := newRig(t, nil)
	r.m.Add(bg, ws, "rule_evaluations", "", 100)
	r.s.totalErr = errors.New("read down")
	if err := r.m.Flush(bg); err != nil {
		t.Fatalf("data is persisted, flush must succeed: %v", err)
	}
	if len(r.n.sent) != 0 {
		t.Fatal("no event without a trusted total")
	}
}

func TestNewRefusesMissingDeps(t *testing.T) {
	if _, err := usage.New(usage.Deps{}); err == nil {
		t.Fatal("empty deps must be refused")
	}
	var nilN *notifier
	if _, err := usage.New(usage.Deps{Sink: newSink(), Clock: a2(), Limits: limits{}, Notify: nilN}); err == nil {
		t.Fatal("typed-nil Notify must be refused")
	}
}
