package db

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

func TestRoutedHandleKeepsTheProfileAndRefusesSystemInAPI(t *testing.T) {
	p := &tenancy.Placement{DatabaseRef: "d1", Status: tenancy.StatusActive}
	ctx := actorCtx(uuid.New(), uuid.New())
	cases := []struct {
		profile Profile
		system  bool
		ok      bool
	}{{ProfileAPI, true, false}, {ProfileAPI, false, true}, {ProfileMigrate, true, false}, {ProfileWorker, true, true},
		{ProfileScheduler, true, true}, {ProfileTest, true, true}}
	for _, c := range cases {
		var roles []Role
		d, err := Open(context.Background(), Config{Profile: c.profile, Router: fakeRouter{got: &roles, sub: &recordDB{}}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		err = d.WithTx(ctx, TxOptions{System: c.system, Placement: p}, noop)
		if c.ok != (err == nil) || !c.ok && (!errors.Is(err, ErrNoSystemPool) || len(roles) != 0) {
			t.Errorf("%s system=%v: err=%v roles=%v", c.profile, c.system, err, roles)
		}
	}
}

type blockPool struct {
	fakePool
	st poolStat
}

func (b *blockPool) begin(ctx context.Context, _ pgx.TxOptions) (pgx.Tx, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (b *blockPool) stat() poolStat { return b.st }

func TestExhaustedPoolWaitsOnlyAcquireTimeout(t *testing.T) {
	bp := &blockPool{st: poolStat{InUse: 1, Max: 1}}
	d, _ := newImpl(ModeNeon, ProfileAPI, &bp.fakePool, nil)
	d.primary = bp
	d.cfg.AcquireTimeout, d.cfg.ConnectTimeout, d.cfg.WakeRetries = 30*time.Millisecond, 400*time.Millisecond, 0
	start := time.Now()
	err := d.WithTx(actorCtx(uuid.New(), uuid.New()), TxOptions{Retry: -1}, noop)
	if el := time.Since(start); !errors.Is(err, context.DeadlineExceeded) || el > 150*time.Millisecond {
		t.Fatalf("slot wait is AcquireTimeout only: %v after %v", err, el)
	}
	bp.st = poolStat{Max: 2}
	start = time.Now()
	_ = d.WithTx(actorCtx(uuid.New(), uuid.New()), TxOptions{Retry: -1}, noop)
	if el := time.Since(start); el < 300*time.Millisecond {
		t.Fatalf("a cold dial keeps ConnectTimeout on top: %v", el)
	}
}

type slowRoles struct {
	fakePool
	release chan struct{}
}

func (s *slowRoles) querier(context.Context) (Querier, error) { return slowQ{s: s}, nil }

type slowQ struct {
	Querier
	s *slowRoles
}

func (q slowQ) Query(ctx context.Context, _ string, _ ...any) (pgx.Rows, error) {
	select {
	case <-q.s.release:
		return &fakeRows{data: [][]any{role("draqen_app", false, false, false)}}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestRoleCheckWaiterHonoursItsOwnDeadline(t *testing.T) {
	sp := &slowRoles{release: make(chan struct{})}
	d, _ := newImpl(ModeNeon, ProfileAPI, &sp.fakePool, nil)
	d.primary = sp
	d.roles.done = false
	d.cfg.AcquireTimeout, d.cfg.ConnectTimeout = time.Second, time.Second
	leader := make(chan error, 1)
	go func() { leader <- d.ready(context.Background()) }()
	time.Sleep(30 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := d.ready(ctx); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 120*time.Millisecond {
		t.Fatalf("waiter must return at its own deadline: %v after %v", err, time.Since(start))
	}
	close(sp.release)
	if err := <-leader; err != nil {
		t.Fatal(err)
	}
	if !d.roles.done {
		t.Fatal("leader result is cached")
	}
}

func TestRoleCheckRunsOnceUnderConcurrency(t *testing.T) {
	sp := &slowRoles{release: make(chan struct{})}
	close(sp.release)
	d, _ := newImpl(ModeNeon, ProfileAPI, &sp.fakePool, nil)
	d.primary = sp
	d.roles.done = false
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = d.ready(context.Background()) }()
	}
	wg.Wait()
	if !d.roles.done || d.roles.err != nil {
		t.Fatalf("done=%v err=%v", d.roles.done, d.roles.err)
	}
}

func TestPanickingHookDoesNotLogItsPayload(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)
	ran := false
	tx := &txn{}
	tx.OnCommit(func(context.Context) { panic(errors.New("postgres://u:SECRETMARKER@h/db")) })
	tx.OnCommit(func(context.Context) { ran = true })
	tx.runHooks(context.Background())
	if strings.Contains(buf.String(), "SECRETMARKER") || strings.Contains(buf.String(), "postgres://") || !ran || buf.Len() == 0 {
		t.Fatalf("ran=%v log=%q", ran, buf.String())
	}
}

func TestSetContextForwardsViewAsSession(t *testing.T) {
	if !strings.Contains(setContextSQL, "app.set_context($1, $2, $3, $4, $8, $9)") {
		t.Fatal(setContextSQL)
	}
}
