package draft

import (
	"encoding/json"

	"github.com/google/uuid"
)

// Version is the schema version of the workflow draft document.
const Version = 1

// Limits of RULE-1 and the DraftPatch schema.
const (
	MaxStatuses = 30
	MaxOps      = 200
)

// Categories in lifecycle order (03 3.2); the order is the one the linear bulk mode follows.
var Categories = []string{"triage", "backlog", "unstarted", "started", "completed", "canceled"}

// Meta is the workflow row part of the document.
type Meta struct {
	NameI18n        map[string]string `json:"name_i18n"`
	DescriptionI18n map[string]string `json:"description_i18n,omitempty"`
	SeedKey         string            `json:"seed_key,omitempty"`
}

type Status struct {
	ID              uuid.UUID         `json:"id"`
	NameI18n        map[string]string `json:"name_i18n"`
	DescriptionI18n map[string]string `json:"description_i18n,omitempty"`
	Category        string            `json:"category"`
	Color           string            `json:"color"`
	CustomerLabel   map[string]string `json:"customer_label,omitempty"`
	SystemKey       string            `json:"system_key,omitempty"`
	IsDefault       bool              `json:"is_default"`
	SortKey         string            `json:"sort_key"`
}

// Subject is one ACL entry; exactly the id that SubjectType names is set.
type Subject struct {
	SubjectType string     `json:"subject_type"`
	RoleID      *uuid.UUID `json:"role_id,omitempty"`
	GroupID     *uuid.UUID `json:"group_id,omitempty"`
	MemberType  string     `json:"member_type,omitempty"`
	Effect      string     `json:"effect"`
}

type Gate struct {
	ID                  uuid.UUID         `json:"id"`
	TransitionID        uuid.UUID         `json:"transition_id"`
	GateType            string            `json:"gate_type"`
	Config              json.RawMessage   `json:"config"`
	ConfigSchemaVersion int               `json:"config_schema_version"`
	WhenFilter          json.RawMessage   `json:"when_filter,omitempty"`
	MessageI18n         map[string]string `json:"message_i18n,omitempty"`
	Position            int               `json:"position"`
	IsEnabled           bool              `json:"is_enabled"`
}

// Transition is an edge; FromStatusID nil is the wildcard edge (any status to To).
type Transition struct {
	ID           uuid.UUID         `json:"id"`
	FromStatusID *uuid.UUID        `json:"from_status_id"`
	ToStatusID   uuid.UUID         `json:"to_status_id"`
	NameI18n     map[string]string `json:"name_i18n,omitempty"`
	IsEnabled    bool              `json:"is_enabled"`
	AccessMode   string            `json:"access_mode"`
	SortKey      string            `json:"sort_key"`
	ACL          []Subject         `json:"acl"`
	Gates        []Gate            `json:"gates"`
}

// Deletion records a status removed by a completed deletion plan (RULE-36).
type Deletion struct {
	StatusID uuid.UUID `json:"status_id"`
	PlanID   uuid.UUID `json:"plan_id"`
}

// Doc is the workflow draft document (03 5.4 without team_issue_types and status_visibility).
type Doc struct {
	V           int          `json:"v"`
	Workflow    Meta         `json:"workflow"`
	Statuses    []Status     `json:"statuses"`
	SLAPauseIDs []uuid.UUID  `json:"sla_pause_status_ids"`
	Transitions []Transition `json:"transitions"`
	Deletions   []Deletion   `json:"deletions"`
}

// Op is one entry of DraftPatch.ops.
type Op struct {
	Op   string          `json:"op"`
	Args json.RawMessage `json:"args"`
}

// Op names of the contract enum.
const (
	OpUpdateMeta     = "workflow.update_meta"
	OpStatusAdd      = "status.add"
	OpStatusUpdate   = "status.update"
	OpStatusReorder  = "status.reorder"
	OpStatusRemove   = "status.remove"
	OpStatusSLAPause = "status.set_sla_pause"
	OpTransUpsert    = "transition.upsert"
	OpTransBulkSet   = "transition.bulk_set"
	OpTransRemove    = "transition.remove"
	OpACLSet         = "acl.set"
	OpGateUpsert     = "gate.upsert"
	OpGateRemove     = "gate.remove"
)

func (d *Doc) status(id uuid.UUID) int {
	for i := range d.Statuses {
		if d.Statuses[i].ID == id {
			return i
		}
	}
	return -1
}

func (d *Doc) transition(id uuid.UUID) int {
	for i := range d.Transitions {
		if d.Transitions[i].ID == id {
			return i
		}
	}
	return -1
}

func (d *Doc) edge(from *uuid.UUID, to uuid.UUID) int {
	for i := range d.Transitions {
		if t := &d.Transitions[i]; t.ToStatusID == to && sameID(t.FromStatusID, from) {
			return i
		}
	}
	return -1
}

func sameID(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
