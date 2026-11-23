package usage_test

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/usage"
	"testing"
	"time"
)

type gatedSink struct {
	*sink
	entered chan struct{}
}

func (s *gatedSink) Upsert(ctx context.Context, rows []usage.Row) error {
	close(s.entered)
	return s.sink.Upsert(ctx, rows)
}

func TestFixFailedInflightBufferDoesNotLose(t *testing.T) {
	var gs *gatedSink
	r := newRig(t, func(d *usage.Deps) {
		d.MaxKeys = 1
		gs = &gatedSink{sink: d.Sink.(*sink), entered: make(chan struct{})}
		d.Sink = gs
	})
	r.s.gate = make(chan struct{})
	r.s.err = errors.New("failure")
	r.m.Add(bg, ws, "api_requests", "a", 1)
	done := make(chan struct{})
	go func() { _ = r.m.Flush(bg); close(done) }()
	<-gs.entered
	r.m.Add(bg, ws, "api_requests", "b", 1)
	close(r.s.gate)
	<-done
	if got := r.m.Used(bg, ws, "api_requests", "a"); got != 1 {
		t.Fatalf("failed flush lost existing staged increment, got %d", got)
	}
}

func TestFixThresholdReadRetry(t *testing.T) {
	r := newRig(t, nil)
	r.s.totalErr = errors.New("unavailable")
	r.m.Add(bg, ws, "rule_evaluations", "", 100)
	if err := r.m.Flush(bg); err != nil {
		t.Fatal(err)
	}
	r.s.totalErr = nil
	if err := r.m.Flush(bg); err != nil {
		t.Fatal(err)
	}
	if len(kinds(r.n)) != 3 {
		t.Fatalf("no threshold retry after recover: %v", kinds(r.n))
	}
}

func TestFixGaugeRollover(t *testing.T) {
	r := newRig(t, nil)
	r.m.Gauge(bg, ws, "issues_active", 250)
	if err := r.m.Flush(bg); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(10 * 24 * time.Hour)
	if got := r.m.Used(context.Background(), ws, "issues_active", ""); got != 250 {
		t.Fatalf("gauge lost across month: got %d", got)
	}
}

func TestFixUsedErrorCannotReturnZero(t *testing.T) {
	r := newRig(t, nil)
	r.s.totalErr = errors.New("db unavailable")
	if got := r.m.Used(bg, ws, "translation_chars", ""); got == 0 {
		t.Fatal("unknown authoritative usage returned as zero")
	}
}

type sumSink struct{ *sink }

func (s *sumSink) Total(ctx context.Context, w uuid.UUID, p time.Time, metric, dim string) (int64, error) {
	if dim == "*" {
		a, _ := s.sink.Total(ctx, w, p, metric, "")
		b, _ := s.sink.Total(ctx, w, p, metric, "provider:1")
		return a + b, nil
	}
	return s.sink.Total(ctx, w, p, metric, dim)
}
func TestFixTranslationThresholdDoesNotCountDimensionsTwice(t *testing.T) {
	r := newRig(t, func(d *usage.Deps) {
		d.Sink = &sumSink{d.Sink.(*sink)}
		d.Limits = limits{n: map[string]int64{"translation.chars_per_month": 100}}
	})
	r.m.Add(bg, ws, "translation_chars", "", 40)
	r.m.Add(bg, ws, "translation_chars", "provider:1", 40)
	if err := r.m.Flush(bg); err != nil {
		t.Fatal(err)
	}
	if len(kinds(r.n)) != 0 {
		t.Fatalf("40 chars produced premature threshold %v", kinds(r.n))
	}
}
