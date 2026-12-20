package entitlements

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"time"

	pe "github.com/manish96170/draqen-api/internal/platform/entitlements"
)

// layers holds the layers of one snapshot with every key resolved to its canonical form (RULE-2).
type layers struct {
	ix                    *index
	noPlan                bool
	over                  map[string][]pe.Override
	licence, addons, plan map[string]json.RawMessage
}

func newLayers(s pe.Snapshot, licensable map[string]bool) *layers {
	ix := buildIndex(s.Features)
	l := &layers{ix: ix, noPlan: s.PlanKey == "", over: map[string][]pe.Override{}}
	l.licence, l.addons, l.plan = ix.normalise(s.License), ix.normalise(s.Addons), ix.normalise(s.Plan)
	for k := range l.licence {
		if !licensable[k] {
			delete(l.licence, k)
		}
	}
	for _, o := range s.Overrides {
		if k, ok := ix.canonical(o.Key); ok {
			l.over[k] = append(l.over[k], o)
		}
	}
	return l
}

// normalise re-keys a layer by canonical key; when a canonical key and an alias are both present the canonical one wins, and among aliases
// the first in key order does. Unknown keys are dropped.
func (ix *index) normalise(m map[string]json.RawMessage) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(m))
	for _, k := range sortedKeys(m) {
		c, ok := ix.canonical(k)
		if !ok {
			continue
		}
		if _, set := out[c]; set && k != c {
			continue
		}
		out[c] = m[k]
	}
	return out
}

// value resolves the canonical key k: unexpired override > licence > add-on (upgrade only) > plan > registry default (F25 8.2, RULE-1,
// RULE-54). A layer value that does not type-check for the kind is the deny value and never falls through to a lower layer; a workspace
// without a plan denies every key.
func (l *layers) value(k string, now time.Time) EffectiveValue {
	f := l.ix.feats[k]
	ev := EffectiveValue{Key: k, Kind: f.Kind, Source: SourceDefault}
	if l.noPlan {
		ev.Value = denyValue(f.Kind)
		return ev
	}
	raw, src := f.Default, SourceDefault
	for _, o := range l.over[k] {
		if o.ExpiresAt == nil || o.ExpiresAt.After(now) {
			raw, src = o.Value, SourceOverride
			break
		}
	}
	if src == SourceDefault {
		raw, src = l.lower(k, f)
	}
	ev.Source, ev.Value = src, canonicalValue(f.Kind, raw)
	return ev
}

func (l *layers) lower(k string, f pe.Feature) (json.RawMessage, string) {
	if v, ok := l.licence[k]; ok {
		return v, SourceLicence
	}
	if v, ok := l.addons[k]; ok && f.Kind == "boolean" && asBool(v) {
		return v, SourceAddon
	}
	if v, ok := l.plan[k]; ok {
		return v, SourcePlan
	}
	return f.Default, SourceDefault
}

func denyValue(kind string) json.RawMessage {
	switch kind {
	case "boolean":
		return json.RawMessage("false")
	case "limit", "quota":
		return json.RawMessage("0")
	}
	return json.RawMessage(`""`)
}

// canonicalValue returns the compact JSON of a layer value, or the deny value when it does not type-check for kind.
func canonicalValue(kind string, raw json.RawMessage) json.RawMessage {
	switch kind {
	case "boolean":
		if b, ok := parseBool(raw); ok {
			return json.RawMessage(strconv.FormatBool(b))
		}
	case "limit", "quota":
		if n, limited, ok := parseLimit(raw); ok {
			if !limited {
				return json.RawMessage("null")
			}
			return json.RawMessage(strconv.FormatInt(n, 10))
		}
	case "enum":
		var s string
		if json.Unmarshal(raw, &s) == nil && s != "" {
			b, _ := json.Marshal(s)
			return b
		}
	}
	return denyValue(kind)
}

func parseBool(raw json.RawMessage) (b, ok bool) {
	return b, json.Unmarshal(raw, &b) == nil && len(bytes.TrimSpace(raw)) > 0 && bytes.TrimSpace(raw)[0] != 'n'
}

func asBool(raw json.RawMessage) bool {
	b, ok := parseBool(raw)
	return ok && b
}

// parseLimit: null is unlimited (limited=false); a non-negative integer up to 2^53 is the cap; anything else is not ok.
func parseLimit(raw json.RawMessage) (n int64, limited, ok bool) {
	t := bytes.TrimSpace(raw)
	if bytes.Equal(t, []byte("null")) {
		return 0, false, true
	}
	var f float64
	if len(t) == 0 || json.Unmarshal(t, &f) != nil || f < 0 || f != math.Trunc(f) || f > 1<<53 {
		return 0, true, false
	}
	return int64(f), true, true
}
