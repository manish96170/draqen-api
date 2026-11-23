package scheduler

import (
	"context"
	"time"
)

// Tick names follow events.md section 6; Run must be idempotent (at-least-once).
type Tick struct {
	Name    string
	Cadence time.Duration
	Run     func(ctx context.Context, due time.Time) error
}
