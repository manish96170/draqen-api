package ratelimit

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
)

type effective struct {
	lim       Limits
	endpoints map[string]int64
	mult      float64
	keyScoped bool // an api_key override matched: the key has its own request and complexity buckets
}

func keyDim(base, keyID string) string { return base + ":key:" + keyID }

func validMult(m float64) bool { return m > 0 && m <= maxMultiplier && !math.IsNaN(m) }

func validAbs(n int64) bool { return n > 0 && n <= maxLimit }

// effective applies the plan multiplier, then overrides: a workspace multiplier replaces the plan multiplier, and a user, oauth_app or
// api_key row replaces it again and may set absolute hourly numbers (absolute numbers are not multiplied). Out-of-range values (non-positive,
// NaN, above the bounds) are ignored. The endpoint defaults (RULE-46) are multiplied; endpoint overrides are absolute. An error means a
// restriction could not be read: the caller denies.
func (e *Engine) effective(ctx context.Context, s Subject, now time.Time) (effective, bool, error) {
	base, ok := e.cfg.Defaults[s.Kind]
	if !ok || base.Requests <= 0 {
		return effective{}, false, nil
	}
	if s.Workspace == uuid.Nil {
		return effective{lim: base, mult: 1, endpoints: e.scaleEndpoints(1, nil)}, true, nil
	}
	c, err := e.loadOverrides(ctx, s.Workspace, now)
	if err != nil {
		return effective{}, false, err
	}
	mult, req, cx := c.mult, float64(base.Requests), float64(base.Complexity)
	ep, abs := map[string]int64{}, map[string]int64{}
	subject, keyScoped := strings.SplitN(s.ID, ":", 2)[0], false
	for pass := 0; pass < 2; pass++ {
		for _, o := range c.ovs {
			if o.ExpiresAt != nil && !o.ExpiresAt.After(now) || (pass == 0) != (o.Kind == "workspace") || !o.matches(s, subject) {
				continue
			}
			if o.Multiplier != nil && validMult(*o.Multiplier) {
				mult = *o.Multiplier
			}
			for k, v := range o.Endpoints {
				if validAbs(v) {
					abs[k] = v
				}
			}
		}
	}
	req, cx = math.Min(req*mult, maxLimit), math.Min(cx*mult, maxLimit)
	for _, o := range c.ovs {
		if o.ExpiresAt != nil && !o.ExpiresAt.After(now) || o.Kind == "workspace" || !o.matches(s, subject) {
			continue
		}
		keyScoped = keyScoped || o.Kind == "api_key"
		if o.Requests != nil && validAbs(*o.Requests) {
			req = float64(*o.Requests)
		}
		if o.Complexity != nil && validAbs(*o.Complexity) && base.Complexity > 0 {
			cx = float64(*o.Complexity)
		}
	}
	for k, v := range e.scaleEndpoints(mult, ep) {
		ep[k] = v
	}
	for k, v := range abs {
		ep[k] = v
	}
	return effective{lim: Limits{int64(req), int64(cx)}, endpoints: ep, mult: mult, keyScoped: keyScoped}, true, nil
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

func (o Override) matches(s Subject, subject string) bool {
	switch o.Kind {
	case "workspace":
		return true
	case "user":
		return (s.Kind == "user" || s.Kind == "app_user") && o.Subject == s.ID
	case "oauth_app":
		return s.Kind == "oauth_app" && o.Subject == subject
	case "api_key":
		return s.KeyID != "" && o.Subject == s.KeyID
	}
	return false
}
