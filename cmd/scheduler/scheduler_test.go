package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func plan(t *testing.T, out *bytes.Buffer, withStore bool, kv ...string) *boot.Plan {
	t.Helper()
	o := bootest.Ports()
	if withStore {
		f, err := objectstore.NewFake(clock.System(), objectstore.FullCaps())
		if err != nil {
			t.Fatal(err)
		}
		o.Objects = f
	}
	kv = append([]string{"DB_APP_DSN", bootest.DSN, "DB_SYSTEM_DSN", bootest.DSN}, kv...)
	p, err := boot.NewPlan(boot.Inputs{Lookup: bootest.Env(kv...), Out: out, Options: o}, db.ProfileScheduler)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSchedulerNeedsAnObjectStoreForTheAuditAnchor(t *testing.T) {
	if _, _, err := build(context.Background(), plan(t, &bytes.Buffer{}, false, "QUEUE_MODE", "postgres")); !errors.Is(err, ErrNoObjectStore) {
		t.Fatalf("err = %v", err)
	}
}

func TestSQSSchedulerFailsFastNamingB461(t *testing.T) {
	p := plan(t, &bytes.Buffer{}, true, "QUEUE_MODE", "sqs", "QUEUE_URLS_JSON", `{"events-sla":"https://q/x"}`)
	if _, _, err := build(context.Background(), p); !errors.Is(err, boot.ErrRelayPublisher) || !strings.Contains(err.Error(), "B46-1") {
		t.Fatalf("err = %v", err)
	}
}

func TestSchedulerLambdaMapsTicksOfThePlatformAndTheAuditChain(t *testing.T) {
	var out bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	// Slots outside the replay horizon are refused before any database work, which proves the tick is registered without a database.
	events := []string{
		`{"tick":"tick-outbox","due":"2001-01-01T00:00:00Z"}`,
		`{"tick":"tick-audit-seal","due":"2001-01-01T00:00:00Z"}`,
		`{"tick":"tick-audit-catchup","due":"2001-01-01T00:00:00Z"}`,
		`{"tick":"tick-nope","due":"2001-01-01T00:00:00Z"}`,
		`{"tick":"","due":""}`,
	}
	rt := bootest.NewRuntime(t, cancel, events...)
	code := run(ctx, plan(t, &out, true, "QUEUE_MODE", "postgres"), func(k string) string {
		if k == "AWS_LAMBDA_RUNTIME_API" {
			return rt.Addr()
		}
		return ""
	}, rt.Client())
	if code != 0 {
		t.Fatalf("code %d: %s", code, out.String())
	}
	got := rt.Posted()
	want := []string{"invalid due time", "invalid due time", "invalid due time", "unknown tick", "invalid tick event"}
	if len(got) != len(want) {
		t.Fatalf("posted %q", got)
	}
	for i, w := range want {
		if !strings.HasPrefix(got[i], "error ") || !strings.Contains(got[i], w) {
			t.Errorf("event %d: %s, want %q", i, got[i], w)
		}
	}
}
