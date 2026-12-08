// Package smart parses and evaluates F18 smart-value templates (section 8.5): lexer, parser, filters,
// per-sink escaping, taint tracking and the evaluation budget. It is a pure library: no database, no tenant data.
package smart

import (
	"fmt"
	"time"
)

// Limits (F18 RULE-23 and RULE-9) and the bounds this package adds so that no input can make evaluation unbounded.
const (
	MaxTemplateBytes = 8 * 1024
	MaxExprs         = 100
	MaxOutputBytes   = 64 * 1024
	TimeBudget       = 50 * time.Millisecond
	MaxSteps         = 100000

	MaxFilters     = 8
	MaxPathSegs    = 16
	MaxIdentLen    = 64
	MaxStringArg   = 256
	MaxIndexDigits = 4

	MaxInputBytes = 1 << 20
	MaxValueDepth = 16
	MaxValueNodes = 10000
)

// Error codes. rules.unknown_namespace, rules.unknown_field, rules.smart_value_internal_to_external and
// smart_value_missing are named in F18; the others are proposed here.
const (
	CodeSyntax             = "rules.smart_value_syntax"
	CodeUnknownFilter      = "rules.smart_value_unknown_filter"
	CodeLimit              = "rules.smart_value_limit"
	CodeBudget             = "rules.smart_value_budget"
	CodeProvider           = "rules.smart_value_provider"
	CodeUnknownNS          = "rules.unknown_namespace"
	CodeUnknownField       = "rules.unknown_field"
	CodeInternalToExternal = "rules.smart_value_internal_to_external"
	CodeMissing            = "smart_value_missing"
)

// Warning codes (trace warnings; never an error).
const (
	WarnMissing = "smart_value_missing"
	WarnType    = "smart_value_type"
)

// Error is a refusal: a stable code, the offset or path it concerns and a text for logs (never for end users).
type Error struct {
	Code   string `json:"code"`
	Pos    int    `json:"pos"`
	Path   string `json:"path,omitempty"`
	Detail string `json:"detail"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("smart: %s at %d %q: %s", e.Code, e.Pos, e.Path, e.Detail)
}

func errAt(code string, pos int, format string, a ...any) *Error {
	return &Error{Code: code, Pos: pos, Detail: fmt.Sprintf(format, a...)}
}

// Warning is a non-fatal trace entry: a missing value renders empty and is reported here.
type Warning struct {
	Code   string `json:"code"`
	Path   string `json:"path"`
	Detail string `json:"detail,omitempty"`
}
