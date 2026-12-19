package gates

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Reasons of Missing.Reason (F06 4.3). requirement reasons (required, invalid, not_exempt, role_not_allowed) belong to fieldcfg and role checks.
const (
	ReasonNoMergedPR      = "no_merged_pr"
	ReasonCommentMissing  = "comment_missing"
	ReasonCommentTooShort = "comment_too_short"
	ReasonCommentNotNew   = "comment_not_new"
	ReasonUnknownGateType = "unknown_gate_type"
	ApplicableTransition  = "transition"
	ApplicableCreate      = "create"
	// RequirementGateType is the type of the zero-UUID pseudo gate that carries field-config requirement failures (F06 8.2, D-F06-10).
	RequirementGateType    = "field_requirement"
	ReasonInvalid          = "invalid"
	maxOverrideReasonRunes = 500
)

// Gate is one workflow_gates row (data-model 03 3.5).
type Gate struct {
	ID            uuid.UUID
	Type          string
	Config        json.RawMessage
	SchemaVersion int
	WhenFilter    json.RawMessage
	MessageI18n   map[string]string
	Position      int
	Enabled       bool
}

// EdgeGates is one workflow_transitions edge with its gates. A nil *EdgeGates means the edge does not exist.
type EdgeGates struct {
	Enabled bool
	Gates   []Gate
}

// CommentInput is the comment sent in the same request (atomic retry, RULE-26).
type CommentInput struct {
	Visibility string // internal | external
	PlainText  string
}

// Override is the gate_override body of the PATCH; it needs the gate.override atom (RULE-23).
type Override struct{ Reason string }

// RunRef names the rule, git or macro run that made a non-interactive change; the run log entry is written against it (Q10).
type RunRef struct {
	Kind  string // rule | git | macro
	RunID uuid.UUID
}

// Change is the write the gates judge. After is the proposed state with the whole PATCH applied; the evaluator hands it to the Matcher only.
type Change struct {
	Workspace, TeamID, IssueID, IssueTypeID, WorkflowID uuid.UUID
	IssueKey                                            string
	Create                                              bool
	From                                                *uuid.UUID
	To                                                  uuid.UUID
	Actor                                               reqctx.Actor
	RunAs                                               uuid.UUID // user a rule, git or macro actor runs as (RULE-18); zero means Actor.UserID
	Via                                                 string
	After                                               any
	// Before is the field state before the change (same shape as After), nil on create. F04 must set it on update: field requirements of mode always then apply to a field this change clears, not to a legacy empty one. Nil on an update means unknown and the check is strict.
	Before any
	// Changed is the set of field keys ("builtin:x", "custom:y") the PATCH or transition payload explicitly includes, even as null, empty or a clear. F04 must supply Changed together with Before on update; nil means unknown. If either is nil on an update the always-requirement check is strict (fail closed), and a non-nil placeholder Before without Changed is not trusted.
	Changed     []string
	NewComment  *CommentInput
	Override    *Override
	BypassGates bool // honoured only with import.bypass_gates and an active grant (RULE-24)
	Run         *RunRef
	Chunk       int       // importer chunk number, part of the gate.bypass_recorded key
	JobID       uuid.UUID // job of a system or importer bypass; Stage needs it (gate.bypassed is ordered per job)
}

// EffectiveUser is the user gates are judged for: the run_as user of non-interactive actors, else the actor.
func (c *Change) EffectiveUser() uuid.UUID {
	if c.RunAs != uuid.Nil {
		return c.RunAs
	}
	return c.Actor.UserID
}

type Missing struct {
	Field  string         `json:"field"`
	Reason string         `json:"reason"`
	Detail map[string]any `json:"detail,omitempty"`
}

// invalidConfig is the fail-closed result of a stored config the type cannot parse (the publish validation of RULE-27 should have stopped it).
func invalidConfig() Result {
	return Result{Missing: []Missing{{Field: "config", Reason: ReasonInvalid}}}
}

type Result struct {
	Passed  bool
	Missing []Missing
	Message string
}

// GateFailure is the `gates[]` shape (F06 2.2; B44-14 owner-approved, wins over the F00 GateInfo).
type GateFailure struct {
	GateID   uuid.UUID `json:"gate_id"`
	GateType string    `json:"gate_type"`
	Message  string    `json:"message"`
	Missing  []Missing `json:"missing"`
}

// Outcome is the verdict over all selected gates (no short-circuit, RULE-15).
type Outcome struct {
	Failures   []GateFailure
	Overridden []uuid.UUID
	Bypassed   []uuid.UUID
	// CanOverride is true only for an interactive actor holding gate.override (RULE-22); it feeds prompt.can_override.
	CanOverride bool
	// OverrideRejected is "reason_invalid" or "not_permitted" when an Override was sent and refused.
	OverrideRejected string
	// NonInteractive is true when a rule, git, macro or import change failed a gate: the caller must roll back and call AfterRollback (Q10).
	NonInteractive bool
	// BypassDenied is set when BypassGates was sent without the atom or grant: the evaluator ran in check mode (RULE-24).
	BypassDenied bool
	// BypassGrant is the import bypass grant that covered a bypass (zero for a system actor).
	BypassGrant uuid.UUID
	// RequirementFailed is true when the field_requirement pseudo gate is among Failures (RULE-21).
	RequirementFailed bool
	types             map[uuid.UUID]string
}

// Preview is the answer of Service.Preview: nothing was applied and nothing staged.
type Preview struct {
	WouldPass   bool
	Failures    []GateFailure
	CanOverride bool
}
