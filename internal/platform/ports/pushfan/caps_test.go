package pushfan

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func TestCapsWrongMapRejected(t *testing.T) {
	bad := []ports.Caps{
		ports.NewCaps([]ports.Cap{CapPush, CapMaxConns}, nil),
		ports.NewCaps(nil, map[ports.Cap]int64{CapPush: 1}),
		ports.NewCaps(nil, map[ports.Cap]int64{CapBidirectional: 1}),
		ports.NewCaps([]ports.Cap{"unknown"}, nil),
		ports.NewCaps([]ports.Cap{CapPush}, map[ports.Cap]int64{CapMaxConns: -1}),
	}
	for i, c := range bad {
		if _, err := NewFake(c, 1); !errors.Is(err, ports.ErrInvalid) {
			t.Errorf("case %d accepted: %v", i, err)
		}
	}
	ok := ports.NewCaps([]ports.Cap{CapPush, CapBidirectional}, map[ports.Cap]int64{CapMaxConns: 0})
	f, err := NewFake(ok, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Subscribe(context.Background(), "c"); !errors.Is(err, ports.ErrLimit) {
		t.Fatalf("max_conns 0 must refuse: %v", err)
	}
}

func TestDroppedSubscriptionReleasesGoroutine(t *testing.T) {
	f := newFake(t, DefaultCaps(), 1)
	before := runtime.NumGoroutine()
	for i := 0; i < 100; i++ {
		if _, err := f.Subscribe(context.Background(), "c"); err != nil {
			t.Fatal(err)
		}
		_ = f.Publish(context.Background(), "c", Event{Type: "a"})
		_ = f.Publish(context.Background(), "c", Event{Type: "a"})
	}
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine()-before > 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if d := runtime.NumGoroutine() - before; d > 2 {
		t.Fatalf("%d goroutines retained after drops", d)
	}
}
