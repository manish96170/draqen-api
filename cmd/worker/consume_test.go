package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

type fakeQueue struct {
	queue.Queue
	subscribed atomic.Int32
	failOn     string
}

func (f *fakeQueue) Subscribe(ctx context.Context, q string, _ queue.Handler, _ queue.SubOpts) error {
	f.subscribed.Add(1)
	if q == f.failOn {
		return errors.New("subscribe failed")
	}
	<-ctx.Done()
	return ctx.Err()
}

type fakeRelay struct {
	ran atomic.Bool
}

func (r *fakeRelay) Run(ctx context.Context) error                     { r.ran.Store(true); <-ctx.Done(); return nil }
func (r *fakeRelay) Sweep(context.Context, time.Duration) (int, error) { return 0, nil }
func (r *fakeRelay) Kick()                                             {}

func handlersFor(r role) map[string]queue.Handler {
	hs := map[string]queue.Handler{}
	for _, q := range r.queues() {
		hs[q] = func(context.Context, queue.Delivery) error { return nil }
	}
	return hs
}

func TestConsumeSubscribesEveryQueueAndRunsTheRelayUntilSIGTERM(t *testing.T) {
	q, rl := &fakeQueue{}, &fakeRelay{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- consume(ctx, &bootstrap.App{Queue: q, Events: rl}, roleEvents, handlersFor(roleEvents), nil)
	}()
	for q.subscribed.Load() < int32(len(boot.EventQueues())) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("a stop by SIGTERM is not an error: %v", err)
	}
	if !rl.ran.Load() {
		t.Error("the events role must run the outbox relay")
	}
}

func TestConsumeStopsEveryQueueWhenOneFails(t *testing.T) {
	q := &fakeQueue{failOn: "jobs-export"}
	err := consume(context.Background(), &bootstrap.App{Queue: q}, roleJobs, handlersFor(roleJobs), nil)
	if err == nil || err.Error() != "subscribe failed" {
		t.Fatalf("err = %v", err)
	}
}
