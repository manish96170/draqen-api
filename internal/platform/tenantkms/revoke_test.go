package tenantkms

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/keybox"
)

type failStore struct {
	Store
	fail bool
}

func (f *failStore) Load(ctx context.Context, ws uuid.UUID) (Record, error) {
	if f.fail {
		return Record{}, fmt.Errorf("marker-sensitive: %w", ports.ErrUnavailable)
	}
	return f.Store.Load(ctx, ws)
}

func TestRegressionStoreFailureFailsClosedWhenWarm(t *testing.T) {
	fs := &failStore{Store: &MemStore{}}
	r := newRig(t, func(c *Config) { c.Store = fs })
	p := place(wsA)
	s, err := r.svc.Seal(bg, p, "pii", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	fs.fail = true
	_, err = r.svc.Open(bg, p, "pii", s)
	if err == nil || strings.Contains(err.Error(), "marker-sensitive") {
		t.Errorf("want sanitized failure, got %v", err)
	}
}

func TestRegressionBoundedRevalidateWindow(t *testing.T) {
	st := &MemStore{}
	win := 30 * time.Second
	r := newRig(t, func(c *Config) { c.Store = st; c.Revalidate = win })
	p := place(wsA)
	s, err := r.svc.Seal(bg, p, "pii", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	other, _ := New(Config{Box: r.box, Store: st, Clock: r.clk, SharedKEK: sharedKEK})
	defer other.Close()
	if err := other.Shred(bg, p); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Open(bg, p, "pii", s); err != nil {
		t.Fatalf("inside the documented window the cached key may still open: %v", err)
	}
	r.clk.Advance(win)
	if _, err := r.svc.Open(bg, p, "pii", s); !errors.Is(err, ErrShredded) {
		t.Errorf("after the window open must fail: %v", err)
	}
}

func TestRegressionRotateWipesCache(t *testing.T) {
	r := newRig(t)
	if _, err := r.svc.Seal(bg, place(wsA), "pii", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Rotate(bg, place(wsA)); err != nil {
		t.Fatal(err)
	}
	if len(r.svc.cache.m) != 0 {
		t.Error("rotation left plaintext keys cached")
	}
}

func TestRegressionConfigValidation(t *testing.T) {
	box, _ := keybox.NewFake(sharedKEK)
	for name, c := range map[string]Config{
		"negative revalidate": {Revalidate: -1}, "huge revalidate": {Revalidate: time.Hour},
		"ttl plus sweep over max": {TTL: MaxDEKTTL, SweepInterval: time.Second},
	} {
		c.Box, c.Store = box, &MemStore{}
		if _, err := New(c); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
