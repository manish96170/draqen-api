package main

import (
	"context"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/adapters"
	"github.com/manish96170/draqen-api/internal/platform/scheduler"
)

// handleTick serves the scheduled owner job: an EventBridge Scheduler event {"tick":"tick-partitions-create","due":"<RFC 3339>"} runs the partition creator on
// the owner connection (the one thing no runtime role can do). The job is idempotent, so a retry or a duplicate delivery is harmless; any other tick name or a
// bad due time is an error that touches nothing.
func handleTick(ctx context.Context, in boot.Inputs, run boot.PartitionsRun, ev customResourceEvent) (customResourceResult, error) {
	name, _, err := adapters.ParseTick(adapters.TickEvent{Tick: ev.Tick, Ticks: ev.Ticks, Due: ev.Due})
	if err != nil {
		return customResourceResult{}, badEvent("tick event is not valid")
	}
	if ev.RequestType != "" || name != scheduler.TickPartitionsCreate {
		return customResourceResult{}, badEvent("the migrate profile serves only the tick " + scheduler.TickPartitionsCreate)
	}
	res, err := boot.MigratePartitions(ctx, in, run)
	return customResourceResult{PhysicalResourceID: physicalID, Data: map[string]any{"Created": len(res.Created), "Existing": res.Existing, "Dropped": len(res.Dropped), "PendingDrop": res.Pending, "Refused": res.Refused}}, err
}
