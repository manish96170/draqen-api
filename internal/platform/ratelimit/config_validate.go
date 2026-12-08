package ratelimit

import (
	"errors"
	"fmt"
	"time"
)

// MaxFailOpen is the longest window in which authenticated traffic may fail open during a store outage. F19 RULE-47 (and batch 18 R2-X6,
// which applies it) says at most 60 s, then 50 % of the limits. This RULING IS BINDING over the earlier five-minute default of D-F00-5
// (DECISIONS-FDOCS.md, F00 section 1126): the later owner decision wins, and a stricter window stays compatible with five minutes.
const MaxFailOpen = 60 * time.Second

// DefaultAggregateRequests is the launch default of the workspace aggregate bucket (R2-X6 closes the open number): the size of one API-key
// user, 2,500 requests/h, multiplied by the plan multiplier. UNVERIFIED like every F19 number; override with Config.Aggregate.
const DefaultAggregateRequests = 2500

// maxLimit bounds every capacity and multiplier product so a hostile or malformed policy never reaches a float-to-int conversion out of range.
// minBuckets is the most dimensions one admission can pin, so one request always fits whatever MaxBuckets says.
const minBuckets = 8

const (
	maxLimit      = 1_000_000_000
	maxMultiplier = 1000
)

// DefaultEndpointLimits are the F19 RULE-46 proposed values (api.endpoint_limits, per credential per hour, multiplied by the plan multiplier).
// POST /v1/oauth/token is limited per client+IP; this engine keys it by the unauthenticated IP subject (the client id is not on Subject).
func DefaultEndpointLimits() map[string]int64 {
	return map[string]int64{
		"POST /v1/oauth/token": 120, "POST /v1/issues/batch-update": 300, "POST /v1/issues/query": 1200,
		"POST /v1/webhooks/{id}/test": 600, "POST /v1/files/presign": 1200,
	}
}

func (c Config) validate() error {
	switch {
	case (c.Store == nil) == (c.TxStore == nil):
		return errors.New("ratelimit: Config needs exactly one of Store and TxStore")
	case c.Metrics == nil:
		return errors.New("ratelimit: Config needs Metrics (the fail-open metric is required by RULE-47)")
	case c.FailOpenFor > MaxFailOpen:
		return fmt.Errorf("ratelimit: FailOpenFor %v exceeds the RULE-47 maximum of %v", c.FailOpenFor, MaxFailOpen)
	}
	for k, l := range c.Defaults {
		if l.Requests < 0 || l.Complexity < 0 || l.Requests > maxLimit || l.Complexity > maxLimit {
			return fmt.Errorf("ratelimit: default limits of %q out of range", k)
		}
	}
	if c.Aggregate.Requests > maxLimit {
		return errors.New("ratelimit: aggregate limit out of range")
	}
	for k, n := range c.EndpointLimits {
		if n <= 0 || n > maxLimit {
			return fmt.Errorf("ratelimit: endpoint limit %q out of range", k)
		}
	}
	return nil
}
