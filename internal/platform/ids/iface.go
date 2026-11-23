package ids

import (
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

const stub = "ids: not implemented (F00-U01)"

// New returns a UUIDv7, monotonic within a process.
func New() uuid.UUID { panic(stub) }

// NewAt returns a UUIDv7 for t (tests, timer events with IK T).
func NewAt(t time.Time) uuid.UUID { panic(stub) }

// Seeded returns a deterministic generator (testkit).
func Seeded(seed int64, clk clock.Clock) func() uuid.UUID { panic(stub) }
