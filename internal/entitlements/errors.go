package entitlements

import (
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

var (
	// ErrUnavailable wraps every read failure (source, matrix, no workspace): the answer is a denial, never "no limit".
	ErrUnavailable = errors.New("entitlements: cannot resolve")
	// ErrUnknownKey is returned by Limit and Enum for a key that is unknown or of another kind.
	ErrUnknownKey = errors.New("entitlements: unknown key or wrong kind")
	// ErrNoPlan is returned when the workspace has no plan row.
	ErrNoPlan = errors.New("entitlements: workspace has no plan")
)

// EntitlementError is a denied check (F25 2.2). Upgradable is false when no upgrade can fix it: the key is unknown, the plan is internal,
// the licence lacks the key or no public plan satisfies the check (RULE-3).
type EntitlementError struct {
	Feature, RequiredPlan, CurrentPlan string
	Limit, Used                        *int64
	Kind                               string
	Upgradable                         bool
	// BlockedBy names the higher-precedence layer that decided the denial ("override" or "licence"); an upgrade cannot overcome it.
	BlockedBy string
}

func (e *EntitlementError) Error() string { return "entitlements: entitlement required: " + e.Feature }

// Status is the wire status: 402 only when the instance config api.entitlement_status is 402 and an upgrade could fix the denial; else 403.
func (e *EntitlementError) Status(configured int) int {
	if e.Upgradable && configured == 402 {
		return 402
	}
	return 403
}

// AppError renders the denial as entitlement_required with extensions {feature, required_plan, current_plan, kind, limit?, used?}.
func (e *EntitlementError) AppError(configured int) *apperr.Error {
	ae := apperr.EntitlementRequired(e.Feature)
	ae.Status = e.Status(configured)
	ae.MessageKey = "entitlement.required." + e.Feature
	ae.Extensions["kind"], ae.Extensions["current_plan"] = e.Kind, e.CurrentPlan
	if e.RequiredPlan != "" {
		ae.Extensions["required_plan"] = e.RequiredPlan
	} else {
		ae.Extensions["required_plan"] = nil
	}
	if e.BlockedBy != "" {
		ae.Extensions["blocked_by"] = e.BlockedBy // documentation only; WithFixedStatus is what keeps the 403
		_ = ae.WithFixedStatus()
	}
	if e.Limit != nil {
		ae.Extensions["limit"] = *e.Limit
	}
	if e.Used != nil {
		ae.Extensions["used"] = *e.Used
	}
	return ae
}
