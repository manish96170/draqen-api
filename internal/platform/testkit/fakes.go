package testkit

import (
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/flags"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

var (
	_ clock.Clock          = (*Clock)(nil)
	_ authz.Authorizer     = (*Authorizer)(nil)
	_ authz.Plan           = (*Plan)(nil)
	_ authz.SnapshotLoader = (*Snapshots)(nil)
	_ authz.Registry       = (*AtomRegistry)(nil)
	_ entitlements.Service = (*Entitlements)(nil)
	_ usage.Meter          = (*Usage)(nil)
	_ flags.Service        = (*Flags)(nil)
	_ obs.Metrics          = (*Metrics)(nil)
	_ jobs.Registry        = (*Jobs)(nil)
	_ queue.SQSAPI         = (*SQS)(nil)
	_ events.Emitter       = (*Emitter)(nil)
)

// Clock is a fake clock that only moves when told to.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

func NewClock(start time.Time) *Clock { return &Clock{now: start.UTC()} }

func (c *Clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }

func (c *Clock) Advance(d time.Duration) { c.mu.Lock(); c.now = c.now.Add(d); c.mu.Unlock() }
