package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

func tickEvent(tick, due string) customResourceEvent {
	return customResourceEvent{Tick: tick, Due: due}
}

func TestScheduledOwnerJobRunsThePartitionCreator(t *testing.T) {
	var got []migrate.PartitionParams
	run := func(_ context.Context, p migrate.PartitionParams) (boot.PartitionSummary, error) {
		got = append(got, p)
		return boot.PartitionSummary{Created: []string{"a", "b"}, Existing: 5}, nil
	}
	var out bytes.Buffer
	res, err := handleTick(context.Background(), migrateInputs("x", &out), run, tickEvent("tick-partitions-create", "2026-12-10T02:00:00Z"))
	if err != nil || len(got) != 1 || got[0].DSN == "" || res.Data["Created"] != 2 || res.Data["Existing"] != 5 {
		t.Fatalf("%v %+v %+v", err, got, res)
	}
}

func TestScheduledOwnerJobRefusesOtherTicksAndBadEventsWithoutTouchingTheDatabase(t *testing.T) {
	run := func(context.Context, migrate.PartitionParams) (boot.PartitionSummary, error) {
		t.Fatal("the creator ran")
		return boot.PartitionSummary{}, nil
	}
	var out bytes.Buffer
	in := migrateInputs("x", &out)
	for _, ev := range []customResourceEvent{tickEvent("tick-outbox", "2026-12-10T02:00:00Z"), tickEvent("tick-partitions-create", "yesterday"), tickEvent("tick-partitions-create", ""),
		{Tick: "tick-partitions-create", Due: "2026-12-10T02:00:00Z", RequestType: "Create"},
		{Ticks: []string{"tick-partitions-create"}, Due: "2026-12-10T02:00:00Z"},
		{Tick: "tick-partitions-create", Ticks: []string{"tick-partitions-create"}, Due: "2026-12-10T02:00:00Z"}} {
		if _, err := handleTick(context.Background(), in, run, ev); err == nil {
			t.Errorf("%+v was served", ev)
		}
	}
}

func TestScheduledOwnerJobFailureFailsTheInvocationWithoutDetail(t *testing.T) {
	run := func(context.Context, migrate.PartitionParams) (boot.PartitionSummary, error) {
		return boot.PartitionSummary{}, errors.New("password=hunter2")
	}
	var out bytes.Buffer
	_, err := handleTick(context.Background(), migrateInputs("x", &out), run, tickEvent("tick-partitions-create", "2026-12-10T02:00:00Z"))
	var se *boot.SafeError
	if !errors.As(err, &se) || strings.Contains(se.Error(), "hunter2") {
		t.Fatalf("%v", err)
	}
}
