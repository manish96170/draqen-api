package adapters

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// TickEvent is the EventBridge Scheduler input of a tick: {"tick":"tick-sla","due":"2026-12-05T10:00:00Z"} (F00 8.11).
type TickEvent struct {
	Tick string `json:"tick"`
	Due  string `json:"due"`
}

var ErrBadTickEvent = errors.New("adapters: invalid tick event")

// ticker is scheduler.Scheduler.Handle; the adapter does not import the scheduler.
type ticker interface {
	Handle(ctx context.Context, name string, due time.Time) error
}

// ParseTick validates a TickEvent: a name and a due time in RFC 3339 are both required (the scheduler never guesses a slot).
func ParseTick(e TickEvent) (string, time.Time, error) {
	if e.Tick == "" {
		return "", time.Time{}, fmt.Errorf("%w: tick is missing", ErrBadTickEvent)
	}
	due, err := time.Parse(time.RFC3339, e.Due)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("%w: due is not RFC 3339", ErrBadTickEvent)
	}
	return e.Tick, due.UTC(), nil
}

// TickHandler is the Lambda entry of the scheduler function: the returned error is the invocation error, so a failed tick is retried
// by EventBridge Scheduler (ticks are idempotent per due slot).
func TickHandler(t ticker) func(context.Context, TickEvent) error {
	return func(ctx context.Context, e TickEvent) error {
		name, due, err := ParseTick(e)
		if err != nil {
			return err
		}
		return t.Handle(ctx, name, due)
	}
}
