package entitlements

import (
	"encoding/json"
	"math"
	"sort"
)

// satisfies reports whether a plan value meets a check on a key of kind: a boolean must be true; a limit or quota must be unlimited or hold
// need (used+add) or more. need is ignored for booleans.
func satisfies(kind string, raw json.RawMessage, need int64) bool {
	switch kind {
	case "boolean":
		return asBool(raw)
	case "limit", "quota":
		n, limited, ok := parseLimit(raw)
		return ok && (!limited || n >= need)
	}
	return false
}

// requiredPlan is the lowest public plan (by rank) whose matrix value satisfies the check, "" when none does (RULE-3). The key must be canonical.
func requiredPlan(m Matrix, ix *index, key string, need int64) string {
	f, ok := ix.feats[key]
	if !ok {
		return ""
	}
	plans := append([]Plan(nil), m.Plans...)
	sort.SliceStable(plans, func(i, j int) bool { return plans[i].Rank < plans[j].Rank })
	for _, p := range plans {
		if !p.Public {
			continue
		}
		if raw, set := m.Values[p.Key][key]; set && satisfies(f.Kind, raw, need) {
			return p.Key
		}
	}
	return ""
}

// needed is used+add for a limit check; ok is false for a negative operand or an overflow (which deny).
func needed(used, add int64) (int64, bool) {
	if used < 0 || add < 0 || used > math.MaxInt64-add {
		return 0, false
	}
	return used + add, true
}
