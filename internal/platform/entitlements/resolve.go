package entitlements

import (
	"bytes"
	"encoding/json"
	"math"
	"sort"
	"time"
)

// Override is an unexpired-or-not workspace_entitlement_overrides row (06 13.5).
type Override struct {
	Key       string
	Value     json.RawMessage
	ExpiresAt *time.Time
}

// Snapshot is everything the resolver needs for one workspace. A missing plan (PlanKey empty) denies every key.
type Snapshot struct {
	PlanKey   string
	Features  []Feature
	Overrides []Override
	License   map[string]json.RawMessage // verified licence payload overrides
	Addons    map[string]json.RawMessage // active add-ons (06 13.5a); upgrade-only
	Plan      map[string]json.RawMessage // plan_entitlements of the workspace's plan
	// Expires is the first instant this snapshot stops being true (period, trial, grace or cancellation end); zero means none. The cache never
	// holds a snapshot past it, so an expiry reads through without waiting for the TTL or an event (F25 RULE-4).
	Expires time.Time
}

type compiled struct {
	ix                    *index
	noPlan                bool
	over                  map[string][]Override
	license, addons, plan map[string]json.RawMessage
}

func (ix *index) normalise(m map[string]json.RawMessage) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(m))
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		c, ok := ix.canonical(k)
		if !ok {
			continue
		}
		if _, isCanon := m[c]; k == c || !isCanon {
			if _, set := out[c]; !set {
				out[c] = m[k]
			}
		}
	}
	return out
}

func compile(s Snapshot) *compiled {
	ix := buildIndex(s.Features)
	c := &compiled{ix: ix, noPlan: s.PlanKey == "", over: map[string][]Override{}}
	c.license, c.addons, c.plan = ix.normalise(s.License), ix.normalise(s.Addons), ix.normalise(s.Plan)
	for _, o := range s.Overrides {
		if k, ok := ix.canonical(o.Key); ok {
			c.over[k] = append(c.over[k], o)
		}
	}
	return c
}

// value resolves override(unexpired) > licence > add-on > plan > registry default (06 13.5, 24.1). known=false: unknown key.
// A nil raw means deny: no plan row, no layer and no default, or a layer that does not type-check never falls through to a lower one.
func (c *compiled) value(key string, now time.Time) (f Feature, raw json.RawMessage, known bool) {
	k, ok := c.ix.canonical(key)
	if !ok {
		return Feature{}, nil, false
	}
	f = c.ix.feats[k]
	if c.noPlan {
		return f, nil, true
	}
	for _, o := range c.over[k] {
		if o.ExpiresAt == nil || o.ExpiresAt.After(now) {
			return f, o.Value, true
		}
	}
	if v, ok := c.license[k]; ok {
		return f, v, true
	}
	if v, ok := c.addons[k]; ok && asBool(v) {
		return f, v, true
	}
	if v, ok := c.plan[k]; ok {
		return f, v, true
	}
	return f, f.Default, true
}

func asBool(raw json.RawMessage) bool {
	var b bool
	return json.Unmarshal(raw, &b) == nil && b
}

// asLimit: null is unlimited; anything but a non-negative integer is the fail-closed limit 0.
func asLimit(raw json.RawMessage) (n int64, limited bool) {
	if raw == nil {
		return 0, true
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return 0, false
	}
	var f float64
	if json.Unmarshal(raw, &f) != nil || f < 0 || f != math.Trunc(f) || f > 1<<53 {
		return 0, true
	}
	return int64(f), true
}

func asEnum(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) != nil || s == "" {
		return "", false
	}
	return s, true
}
