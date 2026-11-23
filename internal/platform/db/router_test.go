package db

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

type fakeRouter struct {
	got   *[]Role
	sub   *recordDB
	err   error
	stats []PoolStat
}

func (r fakeRouter) For(_ context.Context, _ tenancy.Placement, role Role) (DB, error) {
	if r.got != nil {
		*r.got = append(*r.got, role)
	}
	return r.sub, r.err
}
func (r fakeRouter) Stats() []PoolStat { return r.stats }
func (r fakeRouter) Evict(string)      {}

type recordDB struct {
	DB
	opts []TxOptions
}

func (r *recordDB) WithTx(ctx context.Context, o TxOptions, fn func(context.Context, Tx) error) error {
	r.opts = append(r.opts, o)
	return nil
}

func openRouted(t *testing.T, r Router) DB {
	t.Helper()
	d, err := Open(context.Background(), Config{Profile: ProfileWorker, Router: r}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestRouterRoutesByPlacementAndRole(t *testing.T) {
	var roles []Role
	sub := &recordDB{}
	d := openRouted(t, fakeRouter{got: &roles, sub: sub})
	p := &tenancy.Placement{DatabaseRef: "d1", Status: tenancy.StatusActive}
	ctx := actorCtx(uuid.New(), uuid.New())
	if err := d.WithTx(ctx, TxOptions{System: true, Placement: p}, noop); err != nil {
		t.Fatal(err)
	}
	if err := d.WithTx(ctx, TxOptions{Placement: p}, noop); err != nil {
		t.Fatal(err)
	}
	if len(roles) != 2 || roles[0] != RoleSystem || roles[1] != RoleApp {
		t.Fatalf("%v", roles)
	}
	if sub.opts[0].Placement != nil || !sub.opts[0].System {
		t.Fatalf("the delegate must not route again: %+v", sub.opts[0])
	}
}

func TestRouterRefusesWithoutPlacementAndOnReadOnly(t *testing.T) {
	sub := &recordDB{}
	d := openRouted(t, fakeRouter{sub: sub})
	ctx := actorCtx(uuid.New(), uuid.New())
	if err := d.WithTx(ctx, TxOptions{System: true}, noop); !errors.Is(err, ErrNoPlacement) {
		t.Fatalf("a System tx without a placement fails outside single_db: %v", err)
	}
	if err := d.Read(ctx, nil); !errors.Is(err, ErrNoPlacement) {
		t.Fatal(err)
	}
	ro := &tenancy.Placement{Status: tenancy.StatusReadOnly}
	cases := []struct {
		o  TxOptions
		ok bool
	}{
		{TxOptions{Placement: ro}, false},
		{TxOptions{Placement: ro, ReadOnly: true}, false},
		{TxOptions{Placement: ro, ReadOnlyHint: true}, false},
		{TxOptions{Placement: ro, ReadOnly: true, ReadOnlyHint: true}, true},
	}
	for i, c := range cases {
		err := d.WithTx(ctx, c.o, noop)
		if c.ok != (err == nil) || (!c.ok && !errors.Is(err, tenancy.ErrTenantReadOnly)) {
			t.Errorf("case %d: %v", i, err)
		}
	}
	if len(sub.opts) != 1 {
		t.Fatalf("only the allowed read reaches a pool: %d", len(sub.opts))
	}
}

func TestRouterErrorPassesThroughAndStatsAreSummed(t *testing.T) {
	boom := errors.New("no route")
	d := openRouted(t, fakeRouter{err: boom, stats: []PoolStat{{Open: 2, Idle: 1, InUse: 1}, {Open: 3, Idle: 3}}})
	if err := d.WithTx(context.Background(), TxOptions{Placement: &tenancy.Placement{}}, noop); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	st := d.Prober().Probe(context.Background())
	if !st.Reachable || st.PoolIdle != 4 || st.PoolInUse != 1 || st.PoolMax != 5 {
		t.Fatalf("%+v", st)
	}
	d.Close()
}

func TestSingleDBModeIgnoresPlacementAndReadOnlyHint(t *testing.T) {
	app := &fakePool{}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	o := TxOptions{Placement: &tenancy.Placement{Status: tenancy.StatusReadOnly}, ReadOnlyHint: true}
	if err := d.WithTx(actorCtx(uuid.New(), uuid.New()), o, noop); err != nil || app.committed != 1 {
		t.Fatalf("single_db: the new fields are a no-op: %v", err)
	}
}
