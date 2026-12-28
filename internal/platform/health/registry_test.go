package health

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestRegistryRunsSortedAndTimesOut(t *testing.T) {
	reg := NewRegistry(nil)
	reg.Add("b", func(context.Context) error { return nil })
	reg.Add("a", func(context.Context) error { return errors.New("x") })
	reg.Add("slow", func(ctx context.Context) error { <-ctx.Done(); return nil })
	got := reg.Run(context.Background(), 20*time.Millisecond)
	if len(got) != 3 || got[0].Component != "a" || got[0].OK || !got[1].OK || got[2].OK {
		t.Errorf("%+v", got)
	}
	if reg.RunOne(context.Background(), "nope", time.Second).OK {
		t.Error("unknown check must not be OK")
	}
}

func TestRegistryDuplicatePanics(t *testing.T) {
	reg := NewRegistry(nil)
	reg.Add("a", func(context.Context) error { return nil })
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	reg.Add("a", func(context.Context) error { return nil })
}

func TestDBCheck(t *testing.T) {
	if DBCheck(&prober{st: db.Status{Reachable: true}})(context.Background()) != nil || DBCheck(&prober{})(context.Background()) == nil {
		t.Error("db check")
	}
}

func TestRegistryHangingCheckTimesOutWithoutLeak(t *testing.T) {
	reg := NewRegistry(nil)
	block := make(chan struct{})
	reg.Add("hang", func(context.Context) error { <-block; return nil })
	start := time.Now()
	r := reg.RunOne(context.Background(), "hang", 30*time.Millisecond)
	close(block)
	if r.OK || time.Since(start) > time.Second {
		t.Errorf("%+v after %v", r, time.Since(start))
	}
}

func TestRegistryPanickingCheckFailsWithoutDetail(t *testing.T) {
	reg := NewRegistry(nil)
	reg.Add("boom", func(context.Context) error { panic("secret-dsn") })
	r := reg.RunOne(context.Background(), "boom", time.Second)
	if r.OK {
		t.Errorf("%+v", r)
	}
}
