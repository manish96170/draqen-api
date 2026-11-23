package fanout_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/fanout"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestStubFailsClosedAndNeverCallsFn(t *testing.T) {
	r := &testkit.Resolver{}
	r.Put(tenancy.Placement{WorkspaceID: uuid.New(), Slug: "a"})
	r.Put(tenancy.Placement{WorkspaceID: uuid.New(), Slug: "b"})
	res := fanout.ForEach(context.Background(), r, tenancy.ListFilter{}, fanout.Options{}, func(context.Context, tenancy.Placement) error {
		t.Fatal("stub must not run fn")
		return nil
	})
	if len(res) != 2 || !errors.Is(res[0].Err, fanout.ErrNotImplemented) || res[1].Placement.Slug != "b" {
		t.Fatal(res)
	}
}

func TestFrozenConstantsMatchSpec(t *testing.T) {
	if fanout.DefaultParallel != 8 || fanout.BreakerThreshold != 3 || fanout.BreakerOpenFor != 30*time.Second {
		t.Fatal("F00 16.3: parallel 8, breaker 3 failures, 30 s")
	}
	got := []fanout.SkipReason{fanout.SkipNone, fanout.SkipIdle, fanout.SkipBreakerOpen, fanout.SkipCanceled}
	want := []string{"", "idle", "breaker_open", "canceled"}
	for i := range got {
		if string(got[i]) != want[i] {
			t.Fatal(got[i])
		}
	}
}
