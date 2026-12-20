package apperr

// BlockedLayer is the higher-precedence entitlement layer that decided a denial.
type BlockedLayer string

const (
	BlockedByOverride BlockedLayer = "override"
	BlockedByLicence  BlockedLayer = "licence"
)

// EntitlementBlocked builds the entitlement_required error of a denial that no plan change can fix: status 403 that Policy.Render keeps
// whatever api.entitlement_status says, and extensions.blocked_by (documentation output only). An unknown layer fails safe: the result is
// the ordinary upgradable EntitlementRequired, never a fixed 403.
func EntitlementBlocked(feature string, layer BlockedLayer) *Error {
	e := EntitlementRequired(feature)
	if layer != BlockedByOverride && layer != BlockedByLicence {
		return e
	}
	e.Status = 403
	e.Extensions["blocked_by"] = string(layer)
	e.fixedStatus = true
	return e
}
