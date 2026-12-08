package main

import (
	"bytes"
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

func u119Plan(t *testing.T, mods []bootstrap.Module, kv ...string) *boot.Plan {
	t.Helper()
	o := bootest.Ports()
	o.FlagsSource = nil
	kv = append([]string{"DB_APP_DSN", bootest.DSN, "DB_SYSTEM_DSN", bootest.DSN, "QUEUE_MODE", "postgres", "DB_POOL_MAX", "10", "FLAGS_SOURCE", "pg"}, kv...)
	p, err := boot.NewPlan(boot.Inputs{Out: &bytes.Buffer{}, Options: o, Modules: mods, Lookup: bootest.Env(kv...)}, db.ProfileWorker)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWorkerWiresCatchUpFlagsSourceAndSharedLimiterTogether(t *testing.T) {
	p := u119Plan(t, []bootstrap.Module{slaModule{}}, "EVENTS_CATCHUP", "true", "EVENTS_CATCHUP_MAX", "4")
	app, _, ev, err := build(context.Background(), p, roleEvents, false)
	if err != nil {
		t.Fatalf("the worker must start with the real flags source and catch-up on: %v", err)
	}
	defer func() { _ = boot.Flush(context.Background(), app) }()
	if ev == nil || ev.CatchUp == nil || ev.Config.OnCatchUp == nil || ev.Config.Limiter == nil || ev.Config.MaxCatchUps != 4 {
		t.Fatalf("catch-up, OnCatchUp and the limiter must be wired together: %+v", ev)
	}
}

func TestWorkerLeavesCatchUpOffWithoutAConsumerOrTheSwitch(t *testing.T) {
	for name, p := range map[string]*boot.Plan{
		"no consumer": u119Plan(t, nil, "EVENTS_CATCHUP", "true"),
		"no switch":   u119Plan(t, []bootstrap.Module{slaModule{}}),
	} {
		app, _, ev, err := build(context.Background(), p, roleEvents, false)
		if err != nil {
			t.Fatal(err)
		}
		if ev.CatchUp != nil || ev.Config.OnCatchUp != nil || ev.Config.Limiter != nil {
			t.Errorf("%s: partly wired", name)
		}
		_ = boot.Flush(context.Background(), app)
	}
}

type tickCatch struct{ due atomic.Int32 }

func (c *tickCatch) CatchUp(context.Context, events.CatchUpSignal) (int, error) { return 0, nil }
func (c *tickCatch) CatchUpDue(context.Context, int) (int, error)               { c.due.Add(1); return 0, nil }
func (c *tickCatch) CatchUpHealth() events.CatchUpHealth                        { return events.CatchUpHealth{} }

func TestConsumeRunsTheCatchUpLoopAndStopsItOnShutdown(t *testing.T) {
	q, c := &fakeQueue{}, &tickCatch{}
	ev := &boot.Events{CatchUp: boot.NewCatchUp(c, 5*time.Millisecond, nil, nil)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- consume(ctx, &bootstrap.App{Queue: q, Events: &fakeRelay{}}, roleEvents, handlersFor(roleEvents), ev)
	}()
	for deadline := time.Now().Add(5 * time.Second); c.due.Load() < 2; time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the catch-up loop never ran")
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("a stop by SIGTERM is not an error: %v", err)
	}
}

type noWorkspaces struct{}

func (noWorkspaces) Resolve(context.Context, string) (identity.Workspace, error) {
	return identity.Workspace{}, tenancy.ErrWorkspaceNotFound
}

func TestSQSWorkerBuildsTheRealDeadRecorderFromTheResolver(t *testing.T) {
	o := bootest.Ports()
	o.RelayPublisher = relayPub{}
	in := boot.Inputs{Out: &bytes.Buffer{}, Options: o, Workspaces: noWorkspaces{}, Lookup: bootest.Env("AWS_LAMBDA_FUNCTION_NAME", "worker-events", "DB_MODE", "pg",
		"DB_APP_DSN", bootest.DSN, "DB_SYSTEM_DSN", bootest.DSN, "QUEUE_MODE", "sqs", "QUEUE_URL_PREFIX", "https://sqs.local/000000000000/")}
	p, err := boot.NewPlan(in, db.ProfileWorker)
	if err != nil {
		t.Fatal(err)
	}
	app, _, _, err := build(context.Background(), p, roleEvents, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = boot.Flush(context.Background(), app) }()
	if p.OnDead == nil {
		t.Fatal("the recorder must be built and wired as OnDead")
	}
}

func TestCatchUpIsRefusedInLambda(t *testing.T) {
	in := boot.Inputs{Out: &bytes.Buffer{}, Options: bootest.Ports(), Lookup: bootest.Env("AWS_LAMBDA_FUNCTION_NAME", "w", "DB_MODE", "pg", "DB_APP_DSN", bootest.DSN,
		"DB_SYSTEM_DSN", bootest.DSN, "QUEUE_MODE", "postgres", "EVENTS_CATCHUP", "true")}
	if _, err := boot.NewPlan(in, db.ProfileWorker); err == nil {
		t.Fatal("no loop runs between Lambda invocations: the switch must be refused")
	}
}
