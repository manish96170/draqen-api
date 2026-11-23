package reqctx

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func TestWithMetaPropagatesClock(t *testing.T) {
	f := clock.Fake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	ctx := WithMeta(context.Background(), &Meta{Clock: f})
	if clock.From(ctx) != clock.Clock(f) {
		t.Fatal("clock.From did not return the meta clock")
	}
	f.Advance(time.Hour)
	if !clock.From(ctx).Now().Equal(f.Now()) {
		t.Fatal("fake advance not visible through clock.From")
	}
}

func TestWithMetaNilClockKeepsDefault(t *testing.T) {
	ctx := WithMeta(context.Background(), &Meta{})
	if _, ok := clock.From(ctx).(*clock.FakeClock); ok {
		t.Fatal("unexpected fake clock")
	}
	if clock.From(ctx).Now().Location() != time.UTC {
		t.Fatal("default clock not UTC")
	}
}

func TestWithMetaNestedReplaces(t *testing.T) {
	a := clock.Fake(time.Unix(1000, 0))
	b := clock.Fake(time.Unix(2000, 0))
	ctx := WithMeta(WithMeta(context.Background(), &Meta{Clock: a}), &Meta{Clock: b})
	if clock.From(ctx) != clock.Clock(b) {
		t.Fatal("nested meta clock did not replace outer")
	}
	ctx = WithMeta(ctx, &Meta{})
	if clock.From(ctx) != clock.Clock(b) {
		t.Fatal("nil-clock nested meta must keep the existing clock")
	}
}

func TestForJobInheritsParentClock(t *testing.T) {
	f := clock.Fake(time.Unix(3000, 0))
	_, child := ForJob(uuid.New(), uuid.Nil, Origin{Type: "scheduler"}, &Meta{Clock: f})
	if child.Clock != clock.Clock(f) {
		t.Fatal("child did not inherit parent clock")
	}
	ctx := WithMeta(context.Background(), child)
	if clock.From(ctx) != clock.Clock(f) {
		t.Fatal("inherited clock not propagated to ctx")
	}
}

func TestForJobChainIDIsUUIDv7(t *testing.T) {
	_, m := ForJob(uuid.New(), uuid.Nil, Origin{Type: "scheduler"}, nil)
	if m.ChainID.Version() != 7 {
		t.Fatalf("chain id version %d, want 7", m.ChainID.Version())
	}
}
