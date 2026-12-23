package usage

import (
	"time"

	"github.com/google/uuid"
)

// Threshold kinds (usage_events.kind).
const (
	KindWarning80    = "warning_80"
	KindWarning95    = "warning_95"
	KindLimitReached = "limit_reached"
	KindLimitCleared = "limit_cleared"
)

// Behaviors of a reached limit (RULE-11, usage_events.behavior).
const (
	BehaviorPaused    = "paused"
	BehaviorBlocked   = "blocked"
	BehaviorThrottled = "throttled"
	// BehaviorInformational never denies (webhook_deliveries). usage_events.behavior has no such value yet: see the PR open items.
	BehaviorInformational = "informational"
)

// Row is one usage_counters merge. Kind counter adds Value, kind gauge sets it. Limit is the limit_snapshot (nil: unlimited).
type Row struct {
	Workspace uuid.UUID
	Metric    string
	Period    time.Time // first day of the month, UTC
	Dimension string
	Gauge     bool
	Value     int64
	Limit     *int64
}

// Stored is a usage_counters row after a merge.
type Stored struct {
	Workspace uuid.UUID
	Metric    string
	Period    time.Time
	Dimension string
	Value     int64
	Limit     *int64 // limit_snapshot
}

// Crossing is one threshold event of a resource in a period.
type Crossing struct {
	Workspace   uuid.UUID
	Resource    string
	Key         string // entitlement key, stored as usage_events.metric
	Period      time.Time
	Kind        string
	Used, Limit int64
	Behavior    string
}

// Reading is the value of one cell: stored total (cached) plus the unflushed buffer for a counter.
type Reading struct{ Stored, Buffered, Value int64 }

// Decision is the answer of Check; Behavior says what a denial does.
type Decision struct {
	Allowed     bool
	Behavior    string
	Used, Limit int64
}

// Config holds the tunables; zero values take the F25 defaults (RULE-8, RULE-14, 2.2).
type Config struct {
	FlushEvery           time.Duration // default 5 s
	FlushAt              int           // default 200 increments
	ReadTTL              time.Duration // default 30 s
	MaxKeys              int           // default 10000 buffered cells
	ProjectionAfterDays  int           // default 3
	ProjectionMinPercent int           // default 20
}

func (c Config) withDefaults() Config {
	if c.FlushEvery <= 0 {
		c.FlushEvery = 5 * time.Second
	}
	if c.FlushAt <= 0 {
		c.FlushAt = 200
	}
	if c.ReadTTL <= 0 {
		c.ReadTTL = 30 * time.Second
	}
	if c.MaxKeys <= 0 {
		c.MaxKeys = 10000
	}
	if c.ProjectionAfterDays <= 0 {
		c.ProjectionAfterDays = 3
	}
	if c.ProjectionMinPercent <= 0 {
		c.ProjectionMinPercent = 20
	}
	return c
}
