package db

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// recDB records the options of every transaction and can fail one of them by index.
type recDB struct {
	DB
	opts []TxOptions
	fail map[int]error
}

func (r *recDB) WithTx(ctx context.Context, o TxOptions, fn func(context.Context, Tx) error) error {
	i := len(r.opts)
	r.opts = append(r.opts, o)
	if err := fn(ctx, nil); err != nil {
		return err
	}
	return r.fail[i]
}

type unit struct{ ws uuid.UUID }

func newClaim(u *unit, ran *int, released *[]unit) Claim[unit] {
	return Claim[unit]{
		Take:      func(context.Context, Tx) (unit, bool, error) { return *u, u != nil, nil },
		Workspace: func(c unit) uuid.UUID { return c.ws },
		Run:       func(context.Context, Tx, unit) error { *ran++; return nil },
		Release:   func(_ context.Context, c unit) error { *released = append(*released, c); return nil },
	}
}

func TestClaimRunsInTwoTransactionsOnTwoPools(t *testing.T) {
	ws, ran, rel := uuid.New(), 0, []unit{}
	r := &recDB{}
	ok, err := newClaim(&unit{ws}, &ran, &rel).Do(context.Background(), r)
	if err != nil || !ok || ran != 1 || len(rel) != 0 {
		t.Fatalf("ok=%v err=%v ran=%d released=%v", ok, err, ran, rel)
	}
	if len(r.opts) != 2 || !r.opts[0].System || r.opts[0].Retry != 0 || r.opts[1].System || r.opts[1].Workspace != ws {
		t.Fatalf("transactions: %+v", r.opts)
	}
}

func TestClaimNothingToClaim(t *testing.T) {
	ran, rel := 0, []unit{}
	c := newClaim(&unit{}, &ran, &rel)
	c.Take = func(context.Context, Tx) (unit, bool, error) { return unit{}, false, nil }
	r := &recDB{}
	if ok, err := c.Do(context.Background(), r); ok || err != nil || len(r.opts) != 1 || ran != 0 {
		t.Fatalf("ok=%v err=%v opts=%d ran=%d", ok, err, len(r.opts), ran)
	}
}

func TestClaimReleasesWhenRunFails(t *testing.T) {
	boom, ran, rel := errors.New("boom"), 0, []unit{}
	u := &unit{uuid.New()}
	c := newClaim(u, &ran, &rel)
	c.Run = func(context.Context, Tx, unit) error { return boom }
	ok, err := c.Do(context.Background(), &recDB{})
	if !ok || !errors.Is(err, boom) || len(rel) != 1 || rel[0] != *u {
		t.Fatalf("ok=%v err=%v released=%v", ok, err, rel)
	}
}

func TestClaimReleasesWhenTakeCommitIsUnknown(t *testing.T) {
	boom, ran, rel := errors.New("commit lost"), 0, []unit{}
	u := &unit{uuid.New()}
	ok, err := newClaim(u, &ran, &rel).Do(context.Background(), &recDB{fail: map[int]error{0: boom}})
	if ok || !errors.Is(err, boom) || len(rel) != 1 || ran != 0 {
		t.Fatalf("ok=%v err=%v released=%v ran=%d", ok, err, rel, ran)
	}
}

func TestClaimWithoutWorkspaceIsReleasedNotRun(t *testing.T) {
	ran, rel := 0, []unit{}
	r := &recDB{}
	ok, err := newClaim(&unit{}, &ran, &rel).Do(context.Background(), r)
	if ok || !errors.Is(err, ErrClaimNoWorkspace) || ran != 0 || len(rel) != 1 || len(r.opts) != 1 {
		t.Fatalf("ok=%v err=%v ran=%d released=%v opts=%d", ok, err, ran, rel, len(r.opts))
	}
}

func TestClaimReleaseErrorIsJoined(t *testing.T) {
	boom, bust, ran, rel := errors.New("boom"), errors.New("bust"), 0, []unit{}
	c := newClaim(&unit{uuid.New()}, &ran, &rel)
	c.Run = func(context.Context, Tx, unit) error { return boom }
	c.Release = func(context.Context, unit) error { return bust }
	if _, err := c.Do(context.Background(), &recDB{}); !errors.Is(err, boom) || !errors.Is(err, bust) {
		t.Fatalf("err=%v", err)
	}
}

func TestClaimReleaseSurvivesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ran, rel := 0, []unit{}
	c := newClaim(&unit{uuid.New()}, &ran, &rel)
	c.Run = func(context.Context, Tx, unit) error { cancel(); return ctx.Err() }
	c.Release = func(rc context.Context, u unit) error { rel = append(rel, u); return rc.Err() }
	if _, err := c.Do(ctx, &recDB{}); !errors.Is(err, context.Canceled) || len(rel) != 1 {
		t.Fatalf("err=%v released=%v", err, rel)
	}
}

func TestClaimConfigAndSwitch(t *testing.T) {
	if _, err := (Claim[unit]{}).Do(context.Background(), &recDB{}); !errors.Is(err, ErrClaimConfig) {
		t.Fatalf("empty claim: %v", err)
	}
	ran, rel := 0, []unit{}
	r := &recDB{}
	c := newClaim(&unit{uuid.New()}, &ran, &rel)
	c.Switch = SwitchSetLocalRole
	if _, err := c.Do(context.Background(), r); !errors.Is(err, ErrRoleSwitchUnsupported) || len(r.opts) != 0 {
		t.Fatalf("set-local-role: err=%v opts=%d", err, len(r.opts))
	}
	c.Switch = "bogus"
	if _, err := c.Do(context.Background(), r); !errors.Is(err, ErrRoleSwitchUnsupported) {
		t.Fatalf("bogus: %v", err)
	}
	for _, s := range []RoleSwitch{"", SwitchTwoPool} {
		if s.Check() != nil {
			t.Fatalf("%q must be supported", s)
		}
	}
}

func TestRunAsAppRefusesNilWorkspace(t *testing.T) {
	if err := RunAsApp(context.Background(), &recDB{}, uuid.Nil, nil, nil); !errors.Is(err, ErrClaimNoWorkspace) {
		t.Fatal(err)
	}
}
