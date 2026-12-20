package entitlements

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
)

func jsonString(raw json.RawMessage, v *string) error { return json.Unmarshal(raw, v) }

func (s *Service) Require(ctx context.Context, ws uuid.UUID, key string) error {
	ld, err := s.load(ctx, ws)
	if err != nil {
		return err
	}
	if ev, ok := s.lookup(ctx, ld, key, "boolean"); ok && asBool(ev.Value) {
		return nil
	}
	return s.deny(ctx, ld, key, KindFeature, 1, nil, nil)
}

func (s *Service) RequireLimit(ctx context.Context, ws uuid.UUID, key string, used, add int64) error {
	ld, err := s.load(ctx, ws)
	if err != nil {
		return err
	}
	lim, err := s.limit(ctx, ld, key)
	if err != nil {
		return s.deny(ctx, ld, key, KindLimit, 0, nil, nil)
	}
	need, valid := needed(used, add)
	if valid && (lim.Unlimited || need <= lim.Value) {
		return nil
	}
	kind := KindLimit
	if ev, _ := s.lookup(ctx, ld, key, "quota"); ev.Kind == "quota" {
		kind = KindQuota
	}
	v := lim.Value
	return s.deny(ctx, ld, key, kind, need, &v, &used)
}

// deny builds the EntitlementError. Upgradable (402 candidate) needs a public plan above the current one that satisfies the check; the
// plan internal, a licence-backed workspace whose licence lacks the key, an unknown key and an unreadable matrix are never upgradable (403).
func (s *Service) deny(ctx context.Context, ld loaded, key, kind string, need int64, limit, used *int64) error {
	e := &EntitlementError{Feature: key, Kind: kind, CurrentPlan: ld.snap.PlanKey, Limit: limit, Used: used}
	k, known := ld.l.ix.canonical(key)
	if !known {
		return e
	}
	e.Feature = k
	m := ld.m
	if src := ld.l.value(k, s.d.Clock.Now()).Source; src == SourceOverride || src == SourceLicence {
		e.BlockedBy = src
	}
	e.RequiredPlan = requiredPlan(m, ld.l.ix, k, need)
	_, licenceHas := ld.l.licence[k]
	licenceLacks := ld.snap.License != nil && !licenceHas
	e.Upgradable = e.RequiredPlan != "" && e.BlockedBy == "" && !licenceLacks && ld.snap.PlanKey != "internal" && rank(m, e.RequiredPlan) > rank(m, ld.snap.PlanKey)
	return e
}

func rank(m Matrix, plan string) int {
	for _, p := range m.Plans {
		if p.Key == plan {
			return p.Rank
		}
	}
	return 1 << 30
}
