package fanout_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/fanout"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestZeroOptionsHaveFiniteDeadline(t *testing.T) {
	ctx, cancel := fanout.PlacementContext(context.Background(), fanout.Options{})
	defer cancel()
	d, ok := ctx.Deadline()
	if !ok || time.Until(d) > fanout.DefaultPlacementTimeout {
		t.Fatal(d, ok)
	}
}

func TestShorterOfParentAndOptionWins(t *testing.T) {
	parent, pc := context.WithTimeout(context.Background(), time.Minute)
	defer pc()
	ctx, cancel := fanout.PlacementContext(parent, fanout.Options{PerPlacementTimeout: time.Hour})
	defer cancel()
	d, _ := ctx.Deadline()
	if pd, _ := parent.Deadline(); !d.Equal(pd) {
		t.Fatal("parent deadline must win when shorter")
	}
	short, sc := fanout.PlacementContext(parent, fanout.Options{PerPlacementTimeout: time.Second})
	defer sc()
	if d, _ := short.Deadline(); time.Until(d) > time.Second {
		t.Fatal("option must win when shorter")
	}
}

func TestFakeBoundsABlockedPlacementWithZeroOptions(t *testing.T) {
	r := &testkit.Resolver{}
	r.Put(tenancy.Placement{WorkspaceID: uuid.New(), Slug: "a"})
	f := &testkit.FanOut{}
	f.ForEach(context.Background(), r, tenancy.ListFilter{}, fanout.Options{}, func(ctx context.Context, _ tenancy.Placement) error {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("fn context must carry a deadline")
		}
		return nil
	})
}

func TestUnknownSkipReasonIsFailure(t *testing.T) {
	for _, s := range []fanout.SkipReason{fanout.SkipNone, fanout.SkipIdle, fanout.SkipBreakerOpen} {
		if (fanout.Result{Skipped: s}).Failed() {
			t.Fatal(s)
		}
	}
	if !(fanout.Result{Skipped: "future"}).Failed() || !(fanout.Result{Err: context.Canceled}).Failed() {
		t.Fatal("unknown skip and Err must be failures")
	}
}

func TestEmptyListIsEmptySuccess(t *testing.T) {
	res := fanout.ForEach(context.Background(), &testkit.Resolver{}, tenancy.ListFilter{}, fanout.Options{}, nil)
	if len(res) != 0 {
		t.Fatal(res)
	}
}
