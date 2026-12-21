package filter

import "errors"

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

// Diagnostic codes of the query language parser (F07 8.4.3, version ql:1). ql.negation_unsupported and ql.ambiguous_value are part of the
// vocabulary shared with the TS parser; this parser pushes every negation down and never emits them.
const (
	QLUnterminatedString  = "ql.unterminated_string"
	QLUnexpectedToken     = "ql.unexpected_token"
	QLUnbalancedParen     = "ql.unbalanced_paren"
	QLEmptyGroup          = "ql.empty_group"
	QLUnknownField        = "ql.unknown_field"
	QLBadOperatorForType  = "ql.bad_operator_for_type"
	QLUnknownValue        = "ql.unknown_value"
	QLAmbiguousValue      = "ql.ambiguous_value"
	QLBadNumber           = "ql.bad_number"
	QLBadDate             = "ql.bad_date"
	QLBadDuration         = "ql.bad_duration"
	QLTooDeep             = "ql.too_deep"
	QLTooComplex          = "ql.too_complex"
	QLFieldForbidden      = "ql.field_forbidden"
	QLEveryNotAllowed     = "ql.every_not_allowed"
	QLNegationUnsupported = "ql.negation_unsupported"
	QLAmbiguousMention    = "ql.ambiguous_mention"
)

// ErrNotPrintable is returned by Print when a document has no canonical query text that parses back to the same normal form.
var ErrNotPrintable = errors.New("filter: document has no canonical query text")
