package testkit

import (
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ids"
)

// Epoch is the fixed start of every test clock (F00 2.2 testkit: fake clock, deterministic ids). Unapproved export (no spec name).
var Epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// NewEpochClock returns the existing fake Clock frozen at Epoch.
func NewEpochClock() *Clock { return NewClock(Epoch) }

// NewIDs returns the deterministic UUIDv7 generator of a seed over clk: same seed and clock readings give the same ids.
func NewIDs(seed int64, clk clock.Clock) func() uuid.UUID { return ids.Seeded(seed, clk) }
