package awssdk

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
)

func within(t *testing.T, d time.Duration, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { f(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatal("did not return in time")
	}
}

// A second caller whose context is cancelled must return while the first load is still running; the load goes on for the others.
func TestSecondCallerCancellationReturnsPromptlyWhileOneLoaderRuns(t *testing.T) {
	var calls atomic.Int32
	started, release := make(chan struct{}, 1), make(chan struct{})
	l := &lazy{load: func(context.Context) (aws.Config, error) {
		calls.Add(1)
		started <- struct{}{}
		<-release
		return aws.Config{Region: "r"}, nil
	}}
	firstCtx, firstCancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() { _, err := l.get(firstCtx); first <- err }()
	<-started
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	within(t, 2*time.Second, func() {
		if _, err := l.get(cctx); !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled second caller: %v", err)
		}
	})
	firstCancel() // the first caller giving up does not poison the load
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("first caller: %v", err)
	}
	third := make(chan aws.Config, 1)
	go func() { cfg, _ := l.get(context.Background()); third <- cfg }()
	close(release)
	if cfg := <-third; cfg.Region != "r" {
		t.Fatalf("a live caller must get the result of the running load: %+v", cfg)
	}
	if _, err := l.get(context.Background()); err != nil || calls.Load() != 1 {
		t.Fatalf("success must be cached: err=%v calls=%d", err, calls.Load())
	}
}

func TestFailureIsDeliveredToWaitersAndNotCached(t *testing.T) {
	var calls atomic.Int32
	boom := errors.New("no config")
	l := &lazy{load: func(context.Context) (aws.Config, error) {
		if calls.Add(1) == 1 {
			return aws.Config{}, boom
		}
		return aws.Config{Region: "ok"}, nil
	}}
	if _, err := l.get(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	cfg, err := l.get(context.Background())
	if err != nil || cfg.Region != "ok" || calls.Load() != 2 {
		t.Fatalf("the next call must load again: %v %+v calls=%d", err, cfg, calls.Load())
	}
}
