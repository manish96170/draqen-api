package testkit

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/admission"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
	"github.com/manish96170/draqen-api/internal/platform/tenantkms"
)

func TestTenancyFakesBehaveAndAreRaceSafe(t *testing.T) {
	ctx := context.Background()
	ws := uuid.New()
	p := tenancy.Placement{WorkspaceID: ws, Slug: "a", Status: tenancy.StatusActive, Limits: tenancy.Limits{MaxConcurrency: 2}}
	r := &Resolver{}
	r.Put(p)
	if _, err := r.Resolve(ctx, uuid.New()); !errors.Is(err, tenancy.ErrUnknownTenant) {
		t.Fatal(err)
	}
	if got, err := r.BySlug(ctx, "a"); err != nil || got.WorkspaceID != ws {
		t.Fatal(got, err)
	}
	g := &Gate{}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rel, err := g.Enter(ctx, p, admission.KindAPIRead); err == nil {
				rel()
				rel()
			}
			r.Invalidate(ws, 1)
			_, _ = r.List(ctx, tenancy.ListFilter{})
		}()
	}
	wg.Wait()
	if g.InFlight(ws) != 0 {
		t.Fatal("release leaked", g.InFlight(ws))
	}
	r1, _ := g.Enter(ctx, p, admission.KindJob)
	r2, _ := g.Enter(ctx, p, admission.KindJob)
	if _, err := g.Enter(ctx, p, admission.KindJob); !errors.Is(err, tenancy.ErrTenantBusy) {
		t.Fatal(err)
	}
	r1()
	r2()
	ro := p
	ro.Status = tenancy.StatusReadOnly
	if _, err := g.Enter(ctx, ro, admission.KindAPIWrite); !errors.Is(err, tenancy.ErrTenantReadOnly) {
		t.Fatal(err)
	}
}

func TestKMSFakeSealOpenShred(t *testing.T) {
	ctx := context.Background()
	p := tenancy.Placement{WorkspaceID: uuid.New()}
	k := &KMS{}
	s, err := k.Seal(ctx, p, "x", []byte("v"))
	if err != nil {
		t.Fatal(err)
	}
	if b, err := k.Open(ctx, p, "x", s); err != nil || string(b) != "v" {
		t.Fatal(b, err)
	}
	if _, err := k.Open(ctx, p, "other", s); err == nil {
		t.Fatal("purpose mismatch must fail")
	}
	if g, _ := k.Rotate(ctx, p); g != 2 {
		t.Fatal(g)
	}
	_ = k.Shred(ctx, p)
	if _, err := k.Open(ctx, p, "x", s); !errors.Is(err, tenantkms.ErrShredded) {
		t.Fatal(err)
	}
}
