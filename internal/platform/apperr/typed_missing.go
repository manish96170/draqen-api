package apperr

import (
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/entitlements"
)

// fromRequired maps the low-level entitlements.RequiredError (returned by Check and CheckLimit when no Renderer is set) to the
// entitlement_required error with the same extensions a Renderer produces, so a missing renderer no longer turns into a generic 500.
// The error carries only catalogue keys and numbers. apperr already depends on entitlements through authz and entitlements never imports
// apperr, so there is no import cycle.
func fromRequired(err error) (*Error, bool) {
	var re *entitlements.RequiredError
	if !errors.As(err, &re) || re == nil {
		return nil, false
	}
	e := EntitlementRequired(re.Feature)
	if re.HasLimit {
		_ = e.ext("key", re.Key).ext("limit", re.Limit).ext("used", re.Used)
	}
	return cause(e, err), true
}
