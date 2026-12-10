package tenancy

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestFailStaticServesActiveUpToTenMinutes(t *testing.T) {
	r, st, clk := newRig(t)
	p := placement("fs", StatusActive, 2)
	st.put(p)
	_, _ = r.Resolve(ctx, p.WorkspaceID)
	st.setDown(true)
	clk.Advance(9 * time.Minute)
	if got, err := r.Resolve(ctx, p.WorkspaceID); err != nil || got.Epoch != 2 {
		t.Fatal("stale placement must serve inside the window", got, err)
	}
	clk.Advance(2 * time.Minute)
	if _, err := r.Resolve(ctx, p.WorkspaceID); !errors.Is(err, ErrControlUnavailable) || errors.Is(err, ErrUnknownTenant) {
		t.Fatal("past staleIfError must fail with ErrControlUnavailable", err)
	}
}

func TestOutageFailsClosedForUncachedAndNonActive(t *testing.T) {
	r, st, clk := newRig(t)
	ro := placement("ro", StatusReadOnly, 1)
	st.put(ro)
	_, _ = r.Resolve(ctx, ro.WorkspaceID)
	st.setDown(true)
	clk.Advance(time.Minute)
	if _, err := r.Resolve(ctx, ro.WorkspaceID); !errors.Is(err, ErrControlUnavailable) {
		t.Fatal("a read_only placement is never served stale", err)
	}
	if _, err := r.Resolve(ctx, uuid.New()); !errors.Is(err, ErrControlUnavailable) {
		t.Fatal("an uncached tenant fails closed during an outage", err)
	}
	if _, err := r.BySlug(ctx, "nobody"); !errors.Is(err, ErrControlUnavailable) {
		t.Fatal(err)
	}
}

func TestDeletionDuringOutageWindowIsNotServedOnceControlRecovers(t *testing.T) {
	r, st, clk := newRig(t)
	p := placement("gone", StatusActive, 1)
	st.put(p)
	_, _ = r.Resolve(ctx, p.WorkspaceID)
	p.Status = StatusDeleted
	st.put(p)
	clk.Advance(time.Minute)
	if _, err := r.Resolve(ctx, p.WorkspaceID); !errors.Is(err, ErrUnknownTenant) {
		t.Fatal(err)
	}
	if _, err := r.BySlug(ctx, "gone"); !errors.Is(err, ErrUnknownTenant) {
		t.Fatal("the slug index must forget the deleted tenant", err)
	}
}

func TestEveryStatusBehaviourOfSection45(t *testing.T) {
	cases := []struct {
		s                    Status
		hiddenFromResolve    bool
		reads, owner, writes bool
		jobs                 bool
		werr                 error
	}{
		{StatusProvisioning, true, false, false, false, false, ErrUnknownTenant},
		{StatusActive, false, true, false, true, true, nil},
		{StatusReadOnly, false, true, false, false, false, ErrTenantReadOnly},
		{StatusSuspended, false, false, true, false, false, ErrTenantReadOnly},
		{StatusMoving, false, true, false, false, true, ErrTenantBusy},
		{StatusExporting, false, true, false, true, true, nil},
		{StatusPendingDeletion, false, false, true, false, false, ErrTenantReadOnly},
		{StatusDeleted, true, false, false, false, false, ErrUnknownTenant},
		{StatusFailed, false, false, false, false, false, ErrPlacementFailed},
	}
	for _, c := range cases {
		t.Run(string(c.s), func(t *testing.T) {
			r, st, _ := newRig(t)
			p := placement("s-"+string(c.s), c.s, 1)
			st.put(p)
			got, err := r.Resolve(ctx, p.WorkspaceID)
			if c.hiddenFromResolve != errors.Is(err, ErrUnknownTenant) || (!c.hiddenFromResolve && (err != nil || got.Status != c.s)) {
				t.Fatal(got, err)
			}
			a := AccessOf(c.s)
			if a.Reads != c.reads || a.OwnerReads != c.owner || a.Writes != c.writes || a.Jobs != c.jobs || !errors.Is(a.WriteErr, c.werr) {
				t.Fatalf("%+v", a)
			}
		})
	}
	if AccessOf("mystery").Writes || AccessOf("mystery").Reads {
		t.Fatal("an unknown status must fail closed")
	}
}
