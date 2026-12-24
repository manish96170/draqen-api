package customers

import "errors"

// Problem codes of the FX table (RULE-55, RULE-57).
const (
	CodeUnknownCurrency = "unknown_currency"
	CodeInvalidRate     = "invalid_rate"
	CodeBaseInRates     = "base_in_rates"
	CodeTooManyRates    = "too_many_rates"
	CodeInvalidAsOf     = "invalid_as_of"
	CodeRebaseConfirm   = "rebase_confirmation_required"
)

var (
	// ErrNoRate: the table has no rate for the currency (RULE-56).
	ErrNoRate = errors.New("customers: no fx rate for the currency")
	// ErrOverflow: the converted amount does not fit an int64.
	ErrOverflow = errors.New("customers: converted amount overflows int64")
	// ErrNoFXSettings: the service was built without the FXSettings port.
	ErrNoFXSettings = errors.New("customers: the fx settings port is not configured")
	// ErrBadRebase: the rebase job is missing a port or run on a job without a workspace.
	ErrBadRebase = errors.New("customers: bad arr_rebase job")
)
