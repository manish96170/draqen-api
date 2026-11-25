package testkit

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

func within(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out")
	}
}

func TestQueueKeepsOtherQueuesAndDeliversLivePublishes(t *testing.T) {
	var q Queue
	_ = q.Publish(ctx, queue.Message{Queue: "a"}, queue.Message{Queue: "b", Kind: "early"})
	ca, cancelA := context.WithCancel(ctx)
	gotA := make(chan struct{})
	go func() {
		_ = q.Subscribe(ca, "a", func(context.Context, queue.Delivery) error { close(gotA); return nil }, queue.SubOpts{})
	}()
	within(t, gotA)
	cancelA()
	cb, cancelB := context.WithCancel(ctx)
	defer cancelB()
	var mu sync.Mutex
	var kinds []string
	done := make(chan struct{})
	go func() {
		_ = q.Subscribe(cb, "b", func(_ context.Context, d queue.Delivery) error {
			mu.Lock()
			kinds = append(kinds, d.Kind)
			n := len(kinds)
			mu.Unlock()
			if n == 2 {
				close(done)
			}
			return nil
		}, queue.SubOpts{})
	}()
	_ = q.Publish(ctx, queue.Message{Queue: "b", Kind: "live"})
	within(t, done)
	if !q.WaitAcks(3, 2*time.Second) {
		t.Fatalf("acks=%d, want 3", q.Acks())
	}
	mu.Lock()
	defer mu.Unlock()
	if kinds[0] != "early" || kinds[1] != "live" || q.Acks() != 3 {
		t.Fatalf("kinds=%v acks=%d", kinds, q.Acks())
	}
}

func TestQueueCancellationStopsBeforeDelivery(t *testing.T) {
	var q Queue
	_ = q.Publish(ctx, queue.Message{Queue: "a"})
	c, cancel := context.WithCancel(ctx)
	cancel()
	err := q.Subscribe(c, "a", func(context.Context, queue.Delivery) error { t.Error("delivered after cancel"); return nil }, queue.SubOpts{})
	if !errors.Is(err, context.Canceled) || q.Acks() != 0 {
		t.Fatalf("err=%v acks=%d", err, q.Acks())
	}
}

func TestQueueNackRedeliversThenDeadLettersAndPermanentDoesNotRetry(t *testing.T) {
	var q Queue
	_ = q.Publish(ctx, queue.Message{Queue: "a", Kind: "flaky"}, queue.Message{Queue: "a", Kind: "bad"})
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	attempts := map[string]int{}
	var mu sync.Mutex
	go func() {
		_ = q.Subscribe(c, "a", func(_ context.Context, d queue.Delivery) error {
			mu.Lock()
			attempts[d.Kind]++
			mu.Unlock()
			if d.Kind == "bad" {
				return Permanent(errors.New("poison"))
			}
			return errors.New("transient")
		}, queue.SubOpts{})
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(q.DeadLettered()) < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if attempts["flaky"] != 3 || attempts["bad"] != 1 || len(q.DeadLettered()) != 2 || q.Nacks() != 2 {
		t.Fatalf("attempts=%v dead=%d nacks=%d", attempts, len(q.DeadLettered()), q.Nacks())
	}
}

func TestQueueCountersAndPayloadsAreRaceFree(t *testing.T) {
	var q Queue
	payload := []byte(`{"a":1}`)
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	for i := 0; i < 20; i++ {
		_ = q.Publish(ctx, queue.Message{Queue: "a", Payload: payload})
	}
	payload[2] = 'X'
	go func() {
		_ = q.Subscribe(c, "a", func(_ context.Context, d queue.Delivery) error { d.Payload[2] = 'Y'; return nil }, queue.SubOpts{})
	}()
	for i := 0; i < 2000 && q.Acks() < 20; i++ {
		_ = q.Published()
		time.Sleep(50 * time.Microsecond)
	}
	if q.Acks() != 20 || string(q.Published()[0].Payload) != `{"a":1}` {
		t.Fatalf("acks=%d payload=%s", q.Acks(), q.Published()[0].Payload)
	}
}
