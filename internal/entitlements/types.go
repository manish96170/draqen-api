package entitlements

import "encoding/json"

// Kinds of EntitlementError (extensions.kind).
const (
	KindFeature            = "feature"
	KindLimit              = "limit"
	KindQuota              = "quota"
	KindLicenceExpired     = "licence_expired"
	KindWorkspaceSuspended = "workspace_suspended"
)

// Sources of an EffectiveValue. SourceAddon is F25 7.12 (RULE-54); the contract enum of EffectiveEntitlement.source does not list it yet.
const (
	SourceOverride = "override"
	SourceLicence  = "licence"
	SourceAddon    = "addon"
	SourcePlan     = "plan"
	SourceDefault  = "default"
)

// MetricUnknownKey counts a lookup of a key that is neither a registry key nor an alias (RULE-1).
const MetricUnknownKey = "entitlement_unknown_key_total"

// Limit is a resolved numeric entitlement: Unlimited means no cap (the stored value is null); otherwise Value is the cap.
type Limit struct {
	Unlimited bool
	Value     int64
}

// EffectiveValue is one resolved key. Value is canonical JSON: true or false, a number or null (unlimited), or a string. A layer value that
// does not match the kind of the key is replaced by the deny value (false, 0, "") and never falls through to a lower layer.
type EffectiveValue struct {
	Key    string
	Kind   string
	Source string
	Value  json.RawMessage
}

// Plan is one row of plans (rank orders the plans, only public plans are offered by required_plan).
type Plan struct {
	Key    string
	Rank   int
	Public bool
}

// Matrix is the plan matrix: Values[plan_key][feature_key] is the plan_entitlements value (canonical feature keys).
type Matrix struct {
	// Licensable holds the canonical keys whose feature_registry.licensable is true (F25 RULE-44): a licence value for any other key is ignored.
	Licensable map[string]bool
	Plans      []Plan
	Values     map[string]map[string]json.RawMessage
}
