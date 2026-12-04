// Package definition decodes, validates, walks and hashes rule definitions (F18 schema v1).
package definition

import "fmt"

// Limits of a definition (F18 RULE-7, RULE-9 and the Definition schema).
const (
	MaxBytes   = 256 * 1024
	MaxDepth   = 8
	MaxActions = 20
	MaxSteps   = 100
)

// Error codes. rules.depth_exceeded and rules.limit_actions are named in F18 section 4; the other two are not and are
// proposed here (open question in the PR).
const (
	CodeInvalid  = "rules.definition_invalid"
	CodeTooLarge = "rules.definition_too_large"
	CodeDepth    = "rules.depth_exceeded"
	CodeActions  = "rules.limit_actions"
)

// Error is a refusal of a definition: a stable code, the path of the offending part and a text for logs (never for users).
type Error struct {
	Code   string `json:"code"`
	Path   string `json:"path"`
	Detail string `json:"detail"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("definition: %s at %q: %s", e.Code, e.Path, e.Detail)
}
