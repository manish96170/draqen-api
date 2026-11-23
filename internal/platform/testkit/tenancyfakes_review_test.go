package testkit

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/admission"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
	"github.com/manish96170/draqen-api/internal/platform/tenantkms"
)

func TestDBRouterRoutesByRefAndRole(t *testing.T) {
	ctx := context.Background()
	app, sys := &DB{}, &DB{}
	r := &DBRouter{}
	r.Route("a", db.RoleApp, app)
	r.Route("a", db.RoleSystem, sys)
	p := tenancy.Placement{DatabaseRef: "a"}
	if d, err := r.For(ctx, p, db.RoleApp); err != nil || d != db.DB(app) {
		t.Fatal(d, err)
	}
	if d, err := r.For(ctx, p, db.RoleSystem); err != nil || d != db.DB(sys) {
		t.Fatal(d, err)
	}
	for _, role := range []db.Role{db.RoleAuth, db.RoleMigrate} {
		if _, err := r.For(ctx, p, role); !errors.Is(err, ErrNoRoute) {
			t.Fatal(role, err)
		}
	}
	if _, err := r.For(ctx, tenancy.Placement{DatabaseRef: "zz"}, db.RoleApp); !errors.Is(err, ErrNoRoute) {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); r.Evict("a"); _ = r.EvictedRefs(); _, _ = r.For(ctx, p, db.RoleApp) }()
	}
	wg.Wait()
}

func TestResolverNoAliasingAndRaceSafeSnapshots(t *testing.T) {
	ctx := context.Background()
	ws := uuid.New()
	ks := map[string]bool{"exports": false}
	r := &Resolver{}
	r.Put(tenancy.Placement{WorkspaceID: ws, Slug: "a", Limits: tenancy.Limits{KillSwitches: ks}})
	ks["exports"] = true
	got, _ := r.Resolve(ctx, ws)
	if got.Limits.KillSwitches["exports"] {
		t.Fatal("Put retained the caller map")
	}
	got.Limits.KillSwitches["exports"] = true
	if again, _ := r.Resolve(ctx, ws); again.Limits.KillSwitches["exports"] {
		t.Fatal("Resolve returned the stored map")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.Invalidate(ws, 1)
			_ = len(r.InvalidatedIDs())
			_, _ = r.List(ctx, tenancy.ListFilter{})
		}()
	}
	wg.Wait()
	if len(r.InvalidatedIDs()) != 8 {
		t.Fatal(len(r.InvalidatedIDs()))
	}
}

func TestGateStatusTable(t *testing.T) {
	kinds := []admission.Kind{admission.KindAPIRead, admission.KindAPIWrite, admission.KindJob, admission.KindWebhookOut,
		admission.KindEmailOut, admission.KindImport, admission.KindExport, admission.KindAI}
	allow := func(ks ...admission.Kind) map[admission.Kind]bool {
		m := map[admission.Kind]bool{}
		for _, k := range ks {
			m[k] = true
		}
		return m
	}
	cases := []struct {
		st   tenancy.Status
		ok   map[admission.Kind]bool
		deny error
	}{
		{tenancy.StatusActive, allow(kinds...), nil},
		{tenancy.StatusExporting, allow(kinds...), nil},
		{tenancy.StatusReadOnly, allow(admission.KindAPIRead, admission.KindExport), tenancy.ErrTenantReadOnly},
		{tenancy.StatusMoving, allow(admission.KindAPIRead), tenancy.ErrTenantBusy},
		{tenancy.StatusSuspended, allow(), tenancy.ErrTenantReadOnly},
		{tenancy.StatusPendingDeletion, allow(), tenancy.ErrTenantReadOnly},
		{tenancy.StatusProvisioning, allow(), tenancy.ErrUnknownTenant},
		{tenancy.StatusDeleted, allow(), tenancy.ErrUnknownTenant},
		{tenancy.StatusFailed, allow(), tenancy.ErrUnknownTenant},
	}
	for _, c := range cases {
		for _, k := range kinds {
			g := &Gate{}
			rel, err := g.Enter(context.Background(), tenancy.Placement{WorkspaceID: uuid.New(), Status: c.st}, k)
			if c.ok[k] != (err == nil) || (err != nil && !errors.Is(err, c.deny)) {
				t.Fatalf("status=%s kind=%s err=%v", c.st, k, err)
			}
			if rel != nil {
				rel()
			}
		}
	}
}

func TestKMSGenerationsAndShred(t *testing.T) {
	ctx := context.Background()
	p := tenancy.Placement{WorkspaceID: uuid.New()}
	k := &KMS{}
	old, _ := k.Seal(ctx, p, "x", []byte("v"))
	if g, _ := k.Rotate(ctx, p); g != 2 {
		t.Fatal(g)
	}
	if b, err := k.Open(ctx, p, "x", old); err != nil || string(b) != "v" {
		t.Fatal("old generation must stay readable", err)
	}
	if fresh, _ := k.Seal(ctx, p, "x", []byte("w")); fresh.Gen != 2 {
		t.Fatal(fresh.Gen)
	}
	bad := old
	bad.Gen = 999
	if _, err := k.Open(ctx, p, "x", bad); !errors.Is(err, ErrUnknownGen) {
		t.Fatal(err)
	}
	if _, err := k.DataKey(ctx, p, 3); !errors.Is(err, ErrUnknownGen) {
		t.Fatal(err)
	}
	if kk, err := k.DataKey(ctx, p, 1); err != nil || kk.Gen != 1 {
		t.Fatal(kk, err)
	}
	_ = k.Shred(ctx, p)
	s, err := k.Seal(ctx, p, "x", []byte("secret"))
	if !errors.Is(err, tenantkms.ErrShredded) || s.Data != nil || s.Gen != 0 {
		t.Fatal(s, err)
	}
	if _, err := k.DataKey(ctx, p, 1); !errors.Is(err, tenantkms.ErrShredded) {
		t.Fatal(err)
	}
	if _, err := k.Rotate(ctx, p); !errors.Is(err, tenantkms.ErrShredded) {
		t.Fatal(err)
	}
}
