package tenantkms

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/keybox"
)

func TestRegressionWarmOtherProcessAfterShred(t *testing.T) {
	r := newRig(t)
	p := place(wsA)
	s, err := r.svc.Seal(bg, p, "pii", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	other, _ := New(Config{Box: r.box, Store: r.store, Clock: r.clk, SharedKEK: sharedKEK})
	if _, err := other.Open(bg, p, "pii", s); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Shred(bg, p); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Open(bg, p, "pii", s); !errors.Is(err, ErrShredded) {
		t.Errorf("warm process opens after completed shred: %v", err)
	}
}

type reviewWrappedErrorBox struct{ keybox.Box }

func (b reviewWrappedErrorBox) GenerateDEK(context.Context, string, []byte) ([]byte, []byte, error) {
	return nil, nil, fmt.Errorf("marker-sensitive: %w", ports.ErrUnavailable)
}
func TestRegressionWrappedTypedErrorLeaks(t *testing.T) {
	r := newRig(t, func(c *Config) { c.Box = reviewWrappedErrorBox{Box: c.Box} })
	_, err := r.svc.Seal(bg, place(wsA), "pii", nil)
	if err == nil || strings.Contains(err.Error(), "marker-sensitive") {
		t.Errorf("foreign error text leaked: %v", err)
	}
}

type reviewBlockedBox struct {
	keybox.Box
	started chan struct{}
	resume  chan struct{}
}

func (b *reviewBlockedBox) Unwrap(ctx context.Context, kek string, wrapped, aad []byte) ([]byte, error) {
	close(b.started)
	<-b.resume
	return b.Box.Unwrap(ctx, kek, wrapped, aad)
}

func TestRegressionInFlightUnwrapAfterShred(t *testing.T) {
	r := newRig(t)
	p := place(wsA)
	s, err := r.svc.Seal(bg, p, "pii", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	b := &reviewBlockedBox{Box: r.box, started: make(chan struct{}), resume: make(chan struct{})}
	service, _ := New(Config{Box: b, Store: r.store, Clock: r.clk, SharedKEK: sharedKEK})
	result := make(chan error, 1)
	go func() { _, err := service.Open(bg, p, "pii", s); result <- err }()
	<-b.started
	if err := service.Shred(bg, p); err != nil {
		t.Fatal(err)
	}
	close(b.resume)
	if err := <-result; !errors.Is(err, ErrShredded) {
		t.Errorf("in-flight open succeeded after local shred: %v", err)
	}
	service.cache.mu.Lock()
	defer service.cache.mu.Unlock()
	if len(service.cache.m) != 0 {
		t.Error("in-flight unwrap repopulated cache after shred")
	}
}

func TestRegressionCachedInvalidPlacementAndCancellation(t *testing.T) {
	r := newRig(t)
	p := place(wsA)
	_, err := r.svc.Seal(bg, p, "pii", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	p.KMSMode = "unknown"
	if _, err := r.svc.DataKey(bg, p, 1); err == nil {
		t.Error("cached data key accepts invalid KMS mode")
	}
	p = place(wsA)
	ctx, cancel := context.WithCancel(bg)
	cancel()
	if _, err := r.svc.DataKey(ctx, p, 1); err == nil {
		t.Error("cached data key accepts canceled context")
	}
}

func TestRegressionExpiredIdleKeyRemains(t *testing.T) {
	r := newRig(t, func(c *Config) { c.SweepInterval = time.Millisecond })
	defer r.svc.Close()
	_, err := r.svc.Seal(bg, place(wsA), "pii", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(6 * time.Minute)
	for i := 0; i < 400; i++ {
		r.svc.cache.mu.Lock()
		n := len(r.svc.cache.m)
		r.svc.cache.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Error("idle expired plaintext key remains resident")
}
