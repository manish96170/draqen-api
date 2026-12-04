package rules

import "encoding/json"

// TriggerType is one of the ten trigger ids of F18 (schema TriggerType).
type TriggerType string

// The ten trigger ids, in the order of the contract enum.
const (
	TriggerIssueCreated       TriggerType = "issue_created"
	TriggerIssueUpdated       TriggerType = "issue_updated"
	TriggerIssueStatusChanged TriggerType = "issue_status_changed"
	TriggerIssueFieldChanged  TriggerType = "issue_field_changed"
	TriggerCommentAdded       TriggerType = "comment_added"
	TriggerSchedule           TriggerType = "schedule"
	TriggerSLAWarning         TriggerType = "sla_warning"
	TriggerSLABreached        TriggerType = "sla_breached"
	TriggerGitPREvent         TriggerType = "git_pr_event"
	TriggerIncomingWebhook    TriggerType = "incoming_webhook"
)

// NodeKind is the kind of a step node.
type NodeKind string

// The four node kinds of the definition schema.
const (
	KindCondition NodeKind = "condition"
	KindIf        NodeKind = "if"
	KindAction    NodeKind = "action"
	KindDelay     NodeKind = "delay"
)

// ScheduleKind is the kind of a schedule trigger.
type ScheduleKind string

// The three schedule kinds.
const (
	ScheduleCron            ScheduleKind = "cron"
	ScheduleInterval        ScheduleKind = "interval"
	ScheduleRelativeToField ScheduleKind = "relative_to_field"
)

// Every struct below has an Extra map. It holds, by exact (case-sensitive) name and in canonical JSON form, the properties
// the schema permits but the struct has no field for, and the modeled properties whose value the field cannot hold or whose
// empty value the field cannot tell from absent (for example an empty "then" array, or an integer above int64). Nothing a
// document says is dropped; Extra and the fields never name the same property.

// Definition is the stored rule document, schema version 1 (F18 components Definition, TriggerDef, Schedule, Node).
// Filters, params and layout are opaque here: the filter AST and the action params are validated by later units.
type Definition struct {
	V       int                        `json:"v"`
	Trigger TriggerDef                 `json:"trigger"`
	Steps   []Node                     `json:"steps"`
	Layout  json.RawMessage            `json:"layout,omitempty"`
	Extra   map[string]json.RawMessage `json:"-"`
}

// TriggerDef is the WHEN part of a definition.
type TriggerDef struct {
	Type     TriggerType                `json:"type"`
	Filters  json.RawMessage            `json:"filters,omitempty"`
	Schedule *Schedule                  `json:"schedule,omitempty"`
	Extra    map[string]json.RawMessage `json:"-"`
}

// Schedule is the schedule of a trigger of type schedule.
type Schedule struct {
	Kind      ScheduleKind               `json:"kind"`
	Cron      string                     `json:"cron,omitempty"`
	Timezone  string                     `json:"timezone,omitempty"`
	IntervalS int                        `json:"interval_s,omitempty"`
	Relative  *Relative                  `json:"relative,omitempty"`
	Extra     map[string]json.RawMessage `json:"-"`
}

// Relative is the relative_to_field part of a schedule.
type Relative struct {
	Field  string                     `json:"field,omitempty"`
	Offset string                     `json:"offset,omitempty"`
	At     string                     `json:"at,omitempty"`
	Filter json.RawMessage            `json:"filter,omitempty"`
	Extra  map[string]json.RawMessage `json:"-"`
}

// Node is one step of a definition. Which fields apply depends on Kind; the schema does not require more than ID and Kind.
type Node struct {
	ID       string                     `json:"id"`
	Kind     NodeKind                   `json:"kind"`
	Label    string                     `json:"label,omitempty"`
	Filter   json.RawMessage            `json:"filter,omitempty"`
	OnFalse  string                     `json:"on_false,omitempty"`
	Then     []Node                     `json:"then,omitempty"`
	Else     []Node                     `json:"else,omitempty"`
	Type     string                     `json:"type,omitempty"`
	Params   json.RawMessage            `json:"params,omitempty"`
	OnError  string                     `json:"on_error,omitempty"`
	RunAs    string                     `json:"run_as,omitempty"`
	Duration string                     `json:"duration,omitempty"`
	Recheck  *bool                      `json:"recheck,omitempty"`
	Extra    map[string]json.RawMessage `json:"-"`
}
