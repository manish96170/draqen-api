package queue

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// dedupFIFO simulates a FIFO queue: an entry whose dedupe id was accepted less than five minutes ago is dropped, an older one is
// delivered again. failCall (1-based) returns a transport error for that call after accepting nothing.
type dedupFIFO struct {
	clk       *clock.FakeClock
	seen      map[string]time.Time
	delivered int
	calls     int
	failCall  int
}

func (f *dedupFIFO) SendBatch(_ context.Context, _ string, es []BatchEntry) (BatchResult, error) {
	f.calls++
	if f.calls == f.failCall {
		return BatchResult{}, errors.New("timeout")
	}
	now := f.clk.Now()
	for _, e := range es {
		if at, ok := f.seen[e.DedupeID]; ok && now.Sub(at) < 5*time.Minute {
			continue
		}
		f.seen[e.DedupeID] = now
		f.delivered++
	}
	return BatchResult{}, nil
}

func setup() (*dedupFIFO, Queue, []Message) {
	clk := clock.Fake(time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	f := &dedupFIFO{clk: clk, seen: map[string]time.Time{}, failCall: 2}
	var ms []Message
	for i := 0; i < 25; i++ {
		ms = append(ms, msg("fifo", "g"+strconv.Itoa(i), "d"+strconv.Itoa(i)))
	}
	return f, NewSQS(f, map[string]string{"fifo": "u.fifo"}, clk), ms
}

func TestPublishErrorListsTheUnsentSuffix(t *testing.T) {
	f, q, ms := setup()
	err := q.Publish(context.Background(), ms...)
	var pe *PublishError
	if !errors.As(err, &pe) || len(pe.Unsent) != 15 || pe.Unsent[0] != 10 || pe.Unsent[14] != 24 || f.delivered != 10 {
		t.Fatalf("err %v delivered %d", err, f.delivered)
	}
}

func TestRetryOfTheUnsentSuffixNeverDuplicates(t *testing.T) {
	f, q, ms := setup()
	var pe *PublishError
	if !errors.As(q.Publish(context.Background(), ms...), &pe) {
		t.Fatal("expected a PublishError")
	}
	f.clk.Advance(6 * time.Minute) // a delayed retry, beyond the dedupe window
	var rest []Message
	for _, i := range pe.Unsent {
		rest = append(rest, ms[i])
	}
	if err := q.Publish(context.Background(), rest...); err != nil || f.delivered != 25 {
		t.Fatalf("err %v delivered %d", err, f.delivered)
	}
}

func TestFullResendDuplicatesOnlyAfterTheWindow(t *testing.T) {
	f, q, ms := setup()
	_ = q.Publish(context.Background(), ms...)
	f.clk.Advance(4 * time.Minute)
	if err := q.Publish(context.Background(), ms...); err != nil || f.delivered != 25 {
		t.Fatalf("within the window the dedupe id absorbs the resend: %v %d", err, f.delivered)
	}
	f2, q2, ms2 := setup()
	_ = q2.Publish(context.Background(), ms2...)
	f2.clk.Advance(6 * time.Minute)
	if err := q2.Publish(context.Background(), ms2...); err != nil || f2.delivered != 35 {
		t.Fatalf("after 5 minutes a full resend delivers the first batch again (documented): %v %d", err, f2.delivered)
	}
}

func TestStandardRejectionIsListedByIndex(t *testing.T) {
	f := &fakeSQS{fail: map[string]BatchFailure{"\"dedupe_key\":\"r\"": {Code: "Throttled", Retryable: true}}}
	err := newQ(f).Publish(context.Background(), msg("std", "", "ok"), msg("std", "", "r"), msg("std", "", "ok2"))
	var pe *PublishError
	if !errors.As(err, &pe) || len(pe.Unsent) != 1 || pe.Unsent[0] != 1 {
		t.Fatalf("%v", err)
	}
}
