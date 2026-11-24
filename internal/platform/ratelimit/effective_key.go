package ratelimit

import (
	"context"
	"math"
	"strings"
	"time"
)

// classify returns the active rows that match the subject, by kind; a malformed matching row is an error (item 30).
func (e *Engine) classify(ctx context.Context, s Subject, c cached, now time.Time) (ws, own, keys []Override, err error) {
	subject := strings.SplitN(s.ID, ":", 2)[0]
	for _, o := range c.ovs {
		if !active(o, now) || !o.matches(s, subject) {
			continue
		}
		if err := o.check(); err != nil {
			e.count(ctx, "ratelimit.override_invalid")
			return nil, nil, nil, err
		}
		switch o.Kind {
		case "workspace":
			ws = append(ws, o)
		case "api_key":
			keys = append(keys, o)
		default:
			own = append(own, o)
		}
	}
	return ws, own, keys, nil
}

// keyLimits is the strictest per-key capacity of the matching api_key rows (0 = no key bucket); their endpoint rows go into abs.
func (e *Engine) keyLimits(base Limits, keys []Override, abs map[string]int64) (req, cx int64) {
	pick := func(cur int64, abs *int64, mult *float64, def int64) int64 {
		n := int64(0)
		switch {
		case abs != nil:
			n = *abs
		case mult != nil && def > 0:
			n = int64(math.Min(float64(def)**mult, maxLimit))
		default:
			return cur
		}
		n = max(n, 1)
		if cur == 0 || n < cur {
			return n
		}
		return cur
	}
	for _, o := range keys {
		req = pick(req, o.Requests, o.Multiplier, base.Requests)
		if base.Complexity > 0 {
			cx = pick(cx, o.Complexity, o.Multiplier, base.Complexity)
		}
		for k, v := range o.Endpoints {
			abs[k] = v
		}
	}
	return req, cx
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
		return (s.Kind == "user" || s.Kind == "app_user") && (s.KeyID == "" || o.Subject == s.KeyID)
	}
	return false
}
