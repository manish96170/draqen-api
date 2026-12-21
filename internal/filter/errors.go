package filter

// Problem codes of Validate (F07 4.1, RULE-3, RULE-9, RULE-11). They travel as `fields[].code` of a validation_failed problem.
const (
	CodeUnknownField   = "filter.unknown_field"
	CodeBadOperator    = "filter.bad_operator"
	CodeBadValue       = "filter.bad_value"
	CodeFieldForbidden = "filter.field_forbidden"
	CodeEmptyOr        = "filter.empty_or"
	CodeTooDeep        = "filter.too_deep"
	CodeTooManyCmp     = "filter.too_many_comparators"
	CodeTooLarge       = "filter.too_large"
	CodeTooManyExists  = "filter.too_many_exists"
	CodeTooManyJoins   = "filter.too_many_joins"
	CodeTooManyValues  = "filter.too_many_values"
	CodeBadDuration    = "filter.bad_duration"
	// Generic field codes (errors.field.*): a wrong JSON shape is invalid, an over-long search string is too_long.
	CodeInvalid = "invalid"
	CodeTooLong = "too_long"
)
