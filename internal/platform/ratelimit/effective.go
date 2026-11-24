package ratelimit

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/google/uuid"
)

type effective struct {
	lim       Limits
	endpoints map[string]int64
	aggMult   float64 // plan and workspace-row multiplier only: the aggregate has one capacity for every credential (R2-B05)
	key       Limits  // extra restrictive per-key buckets (zero = none); the shared user bucket always applies too (R2-B06)
}

var errBadPolicy = errors.New("ratelimit: malformed override or multiplier")

func keyDim(base, keyID string) string { return base + ":key:" + keyID }

// unknownKey names the per-key bucket of a key-authenticated subject without a KeyID: it is bound by the strictest api_key override of the
// workspace rather than silently skipping them (fail closed, R2-B06).
const unknownKey = "?"

func validMult(m float64) bool { return m > 0 && m <= maxMultiplier && !math.IsNaN(m) }

func validAbs(n int64) bool { return n > 0 && n <= maxLimit }

func active(o Override, now time.Time) bool { return o.ExpiresAt == nil || o.ExpiresAt.After(now) }

// check refuses a matching row that carries a malformed value: skipping it could drop a restriction (item 30).
func (o Override) check() error {
	if o.Multiplier != nil && !validMult(*o.Multiplier) || o.Requests != nil && !validAbs(*o.Requests) ||
		o.Complexity != nil && !validAbs(*o.Complexity) {
		return errBadPolicy
	}
	for _, v := range o.Endpoints {
		if !validAbs(v) {
			return errBadPolicy
		}
	}
	return nil
}

// effective applies the plan multiplier, then overrides: a workspace multiplier replaces the plan multiplier, and a user or oauth_app row
// replaces it again and may set absolute hourly numbers (absolute numbers are not multiplied). An api_key row never changes the shared
// buckets: it adds a per-key bucket (absolute numbers or a multiplier of the default). The endpoint defaults (RULE-46) are multiplied;
// endpoint overrides are absolute. A malformed matching row, a capacity below one request, or an unreadable restriction denies (error).
func (e *Engine) effective(ctx context.Context, s Subject, now time.Time) (effective, bool, error) {
	base, ok := e.cfg.Defaults[s.Kind]
	if !ok || base.Requests <= 0 {
		return effective{}, false, nil
	}
	if s.Workspace == uuid.Nil {
		return effective{lim: base, aggMult: 1, endpoints: e.scaleEndpoints(1, nil)}, true, nil
	}
	c, err := e.loadOverrides(ctx, s.Workspace, now)
	if err != nil {
		return effective{}, false, err
	}
	ws, own, keys, err := e.classify(ctx, s, c, now)
	if err != nil {
		return effective{}, false, err
	}
	mult, abs := c.mult, map[string]int64{}
	for _, o := range ws {
		if o.Multiplier != nil {
			mult = *o.Multiplier
		}
	}
	aggMult := mult
	req, cx := float64(base.Requests), float64(base.Complexity)
	for _, o := range append(ws, own...) {
		if o.Kind != "workspace" && o.Multiplier != nil {
			mult = *o.Multiplier
		}
		for k, v := range o.Endpoints {
			abs[k] = v
		}
	}
	req, cx = math.Min(req*mult, maxLimit), math.Min(cx*mult, maxLimit)
	for _, o := range own {
		if o.Requests != nil {
			req = float64(*o.Requests)
		}
		if o.Complexity != nil && base.Complexity > 0 {
			cx = float64(*o.Complexity)
		}
	}
	kreq, kcx := e.keyLimits(base, keys, abs)
	if req < 1 || base.Complexity > 0 && cx < 1 {
		return effective{}, false, errBadPolicy
	}
	ep := e.scaleEndpoints(mult, nil)
	for k, v := range abs {
		ep[k] = v
	}
	for _, v := range ep {
		if v < 1 {
			return effective{}, false, errBadPolicy
		}
	}
	return effective{lim: Limits{int64(req), int64(cx)}, endpoints: ep, aggMult: aggMult, key: Limits{kreq, kcx}}, true, nil
}

func (e *Engine) scaleEndpoints(mult float64, into map[string]int64) map[string]int64 {
	if into == nil {
		into = map[string]int64{}
	}
	for k, n := range e.cfg.EndpointLimits {
		into[k] = int64(math.Min(float64(n)*mult, maxLimit))
	}
	return into
}
