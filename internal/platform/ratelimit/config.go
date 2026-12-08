package ratelimit

import (
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// Limits are per-hour capacities. Complexity 0 means the subject has no complexity bucket.
type Limits struct{ Requests, Complexity int64 }

// DefaultLimits are the F19 RULE-43 numbers (UNVERIFIED Draqen defaults, instance config api.rate_limits): API key 2,500 and 3,000,000;
// OAuth 5,000 and 2,000,000; unauthenticated per IP 600 and 100,000; first-party UI 20,000 requests, not itemised.
func DefaultLimits() map[SubjectKind]Limits {
	return map[SubjectKind]Limits{
		"user": {2500, 3_000_000}, "app_user": {2500, 3_000_000}, "oauth_app": {5000, 2_000_000},
		"ip": {600, 100_000}, "ui": {20_000, 0},
	}
}

// Config builds an Engine. Store is required. Zero values take the defaults noted.
type Config struct {
	Clock             clock.Clock
	Store             Store          // the shared store of the worker and test profiles; exactly one of Store and TxStore
	TxStore           TxStore        // the api profile: transaction-only (APIStore), flushed by Attach inside request transactions
	Plans             Multipliers    // nil: multiplier 1
	Overrides         OverrideSource // nil: no overrides
	Metrics           obs.Metrics
	Defaults          map[SubjectKind]Limits // nil: DefaultLimits()
	Aggregate         Limits                 // workspace aggregate; Requests 0 = DefaultAggregateRequests, negative = off
	EndpointLimits    map[string]int64       // "METHOD /pattern" -> requests per hour (api.endpoint_limits); nil: DefaultEndpointLimits()
	EnforceComplexity bool                   // false = shadow mode (F19c launch): counted and reported, never denies
	FlushEvery        time.Duration          // 1s
	FlushAfter        int                    // 25 admits
	MaxBuckets        int                    // 100000 local buckets (at least minBuckets); a new key beyond it is denied (fail closed)
	MaxUsageRows      int                    // 10000 pending usage rows; beyond it rows are dropped and counted
	FailOpenFor       time.Duration          // 60s (the maximum) of store failure before authenticated traffic drops to 50 % of limits
	StoreTimeout      time.Duration          // 2s deadline of every store call
	MaxOverrideCache  int                    // 10000 workspaces in the override cache
	OverrideTTL       time.Duration          // 30s
	// MaxRetryBatches bounds the unacknowledged per-workspace batches of a TxStore (1024, each at most MaxTxItems deltas and MaxTxItems usage rows). Beyond it the
	// oldest batch is dropped and counted (Lost), so memory stays bounded however many workspaces rolled back.
	MaxRetryBatches int
	RetryLease      time.Duration // 5s: a batch sent by a transaction is not sent by another one until this passes (a rollback gives no signal)
}

func (c Config) withDefaults() Config {
	if c.Clock == nil {
		c.Clock = clock.System()
	}
	if c.Defaults == nil {
		c.Defaults = DefaultLimits()
	}
	if c.FlushEvery <= 0 {
		c.FlushEvery = time.Second
	}
	if c.FlushAfter <= 0 {
		c.FlushAfter = 25
	}
	if c.MaxBuckets <= 0 {
		c.MaxBuckets = 100_000
	}
	c.MaxBuckets = max(c.MaxBuckets, minBuckets)
	if c.MaxUsageRows <= 0 {
		c.MaxUsageRows = 10_000
	}
	if c.FailOpenFor <= 0 {
		c.FailOpenFor = 60 * time.Second
	}
	if c.StoreTimeout <= 0 {
		c.StoreTimeout = 2 * time.Second
	}
	if c.MaxOverrideCache <= 0 {
		c.MaxOverrideCache = 10_000
	}
	if c.Aggregate.Requests == 0 {
		c.Aggregate.Requests = DefaultAggregateRequests
	}
	if c.EndpointLimits == nil {
		c.EndpointLimits = DefaultEndpointLimits()
	}
	if c.MaxRetryBatches <= 0 {
		c.MaxRetryBatches = 1024
	}
	if c.RetryLease <= 0 {
		c.RetryLease = 5 * time.Second
	}
	if c.OverrideTTL <= 0 {
		c.OverrideTTL = 30 * time.Second
	}
	return c
}
