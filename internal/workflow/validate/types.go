package validate

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

// Validation codes (03 3.32, workflow) plus the structural codes of this unit.
const (
	CodeNoDefault          = "workflow.no_default_status"
	CodeNoCompleted        = "workflow.no_completed_status"
	CodeNoCanceled         = "workflow.no_canceled_status"
	CodeDuplicateNotCancel = "workflow.duplicate_target_not_canceled"
	CodeTooManyStatuses    = "workflow.too_many_statuses"
	CodeStatusUnreachable  = "workflow.status_unreachable"
	CodeStrictNoTransition = "workflow.strict_without_transitions"
	CodeUnmappedIssues     = "workflow.unmapped_issues"
	CodeDeletedReferenced  = "workflow.deleted_status_referenced"
	CodeACLEmptyAllow      = "workflow.acl_empty_allow_list"
	// Structural and warning codes added by this unit; none is a 03 3.32 code, all are OPEN items of the PR.
	CodeOneDefault        = "workflow.multiple_default_status"
	CodeDefaultCategory   = "workflow.default_status_category"
	CodeEndpointUnknown   = "workflow.transition_endpoint_unknown"
	CodeACLSubjectMissing = "workflow.acl_subject_missing"
	CodeGateTransition    = "workflow.gate_transition_unknown"
	// A fact the check needs was not supplied: absence is an error, never zero (fail closed). Params: fact.
	CodeFactsMissing        = "workflow.validation_facts_missing"
	CodeRemovedFactsMissing = "workflow.removed_status_facts_missing"
)

// Gate codes come from gates.Registry.ValidateConfig (RULE-27).
const (
	CodeGateUnknownType = "workflow.gate_unknown_type"
	CodeGateConfig      = "workflow.gate_config_invalid"
	CodeGateEntitlement = "workflow.gate_entitlement_missing"
)

const (
	ModeStrict = "strict"
	ModeFree   = "free"
)

// Item is one entry of errors or warnings: the ValidationItem of the contract. Params are the message parameters.
type Item struct {
	Code   string         `json:"code"`
	Path   string         `json:"path"`
	Params map[string]any `json:"params,omitempty"`
}

// MessageKey is the i18n key of the item (RULE-61).
func (i Item) MessageKey() string { return "validation." + i.Code }

// Result is the validation result of schema v1 (03 3.32). OK is true iff there is no error; warnings never block.
type Result struct {
	OK       bool           `json:"ok"`
	Errors   []Item         `json:"errors"`
	Warnings []Item         `json:"warnings"`
	Stats    map[string]int `json:"stats"`
}

// TeamUse is a team whose issue types use the workflow, with its transition mode.
type TeamUse struct {
	TeamID uuid.UUID
	Mode   string
}

// GateChecker is *gates.Registry: it returns "" or the gate code of RULE-27.
type GateChecker interface {
	ValidateConfig(key string, cfg json.RawMessage, hasEntitlement func(string) bool) string
}

// Facts is everything Run reads outside the documents.
type Facts struct {
	// Teams: nil means "not supplied" (an error); an empty non-nil slice means no team uses the workflow.
	Teams          []TeamUse
	Gates          GateChecker
	HasEntitlement func(key string) bool
	RoleExists     func(id uuid.UUID) bool
	GroupExists    func(id uuid.UUID) bool
	// IssueCount and References hold, for every removed status without a plan, the issue count and the config_references count. A missing key
	// is "not supplied" (error); an explicit 0 passes. RoleExists and GroupExists are required when a restricted ACL names a role or group.
	IssueCount map[uuid.UUID]int
	References map[uuid.UUID]int
}

// Input is the documents: Live is the published snapshot (nil for a new workflow), Draft the proposed one.
type Input struct {
	Live  *draft.Doc
	Draft draft.Doc
	Facts Facts
}

// ToConfig adapts the result to the config engine's Validation; Message carries the i18n key.
func (r Result) ToConfig() config.Validation {
	conv := func(in []Item) []config.Issue {
		out := make([]config.Issue, 0, len(in))
		for _, i := range in {
			out = append(out, config.Issue{Code: i.Code, Path: i.Path, Message: i.MessageKey()})
		}
		return out
	}
	return config.Validation{OK: r.OK, Errors: conv(r.Errors), Warnings: conv(r.Warnings), Stats: r.Stats}
}
