package entitlements

// F06 keys and ceilings. D-F06-6: the Free plan has no extra caps on workflows, gates or custom fields; only the plan-independent
// safety ceilings below apply, on every plan. F06-40 pins this with a parity test over the plan matrix.
const (
	F06KeyWorkflowsMax    = "workflows.max"     // unlimited (null) on every plan
	F06KeyCustomFieldsMax = "custom_fields.max" // equals F06MaxCustomFields on every plan
	F06KeyGatesMax        = "gates.max"         // documented, but not a registry key: gates are not capped
)

// F06MaxCustomFields is the safety ceiling of active custom fields per workspace (F06 RULE-39), the same on every plan.
const F06MaxCustomFields = 200

// F06AlwaysTrueKeys are the boolean keys granted on every plan, Free included. No F06 operation may be marked x-entitlement with one.
var F06AlwaysTrueKeys = []string{"workflow_custom", "issue_types_custom", "gates", "custom_fields"}

// F06LimitKeys are the limit keys the parity test compares across plans.
var F06LimitKeys = []string{F06KeyWorkflowsMax, F06KeyCustomFieldsMax}
