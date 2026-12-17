package publish

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

// DomainName is the config domain of this plug-in.
const DomainName = "workflow"

// Values of the SLA pause write-through (the draft supports one pause kind, F06 4.2).
const (
	AppliesToResolution = "resolution"
	ReasonWaitingOnCust = "waiting_on_customer"
	SLASource           = "workflow_publish"
)

// RecomputeKind is the job that refreshes the denormalised issues.status_category after a category change (RULE-4).
const RecomputeKind = "issues.recompute_status_category"

// PauseChange is one SLA pause toggle to write through to 05.
type PauseChange struct {
	StatusID  uuid.UUID
	AppliesTo string
	ReasonKey string
	Enabled   bool
}

// StatusChange is a status present on both sides with at least one difference; Fields names the changed attributes of the event ("sla_pause"
// included), Row says that a column differs.
type StatusChange struct {
	Old    draft.Status
	New    draft.Status
	Fields []string
	Row    bool
}

// EdgeEnds are the endpoints of a transition of the draft, kept for the references of its gates.
type EdgeEnds struct {
	From *uuid.UUID
	To   uuid.UUID
}

// Plan is the difference between the live workflow and the draft document, computed by Diff.
type Plan struct {
	Workflow        uuid.UUID
	Version         int // published_version after the write; the version of every event of the publish
	MetaChanged     bool
	Meta            draft.Meta
	Reordered       bool
	Order           []uuid.UUID
	StatusAdded     []draft.Status
	StatusRevived   []draft.Status
	StatusUpdated   []StatusChange
	StatusRemoved   []draft.Status
	TransAdded      []draft.Transition
	TransUpdated    []draft.Transition
	TransRemoved    []draft.Transition
	ACLReplaced     []draft.Transition
	GatesAdded      []draft.Gate
	GatesUpdated    []draft.Gate
	GatesRemoved    []draft.Gate
	Pauses          []PauseChange
	Ends            map[uuid.UUID]EdgeEnds
	Paused          map[uuid.UUID]bool
	CategoryChanged []uuid.UUID
}

// Empty reports a plan that changes nothing.
func (p Plan) Empty() bool {
	return !p.MetaChanged && !p.Reordered && len(p.StatusAdded)+len(p.StatusRevived)+len(p.StatusUpdated)+len(p.StatusRemoved) == 0 &&
		len(p.TransAdded)+len(p.TransUpdated)+len(p.TransRemoved)+len(p.ACLReplaced) == 0 &&
		len(p.GatesAdded)+len(p.GatesUpdated)+len(p.GatesRemoved)+len(p.Pauses) == 0
}

// VersionRow is one config_versions row of a workflow; Snapshot is set by Get only.
type VersionRow struct {
	ID           uuid.UUID
	Number       int
	Source       string
	Comment      *string
	DiffSummary  map[string]int
	RestoredFrom *int
	PublishedBy  *uuid.UUID
	PublishedAt  time.Time
	Snapshot     json.RawMessage
}

// VersionPage is one keyset page of versions, newest first.
type VersionPage struct {
	Nodes   []VersionRow
	HasNext bool
}

// DraftRef is the open (or last published) draft of a workflow as the publish call sees it.
type DraftRef struct {
	ID        uuid.UUID
	Version   int
	Status    string
	VersionID uuid.UUID
	Number    int
}

// Subject is the config subject of a workflow.
func Subject(wf uuid.UUID) config.Subject { return config.Subject{Domain: DomainName, ID: wf} }
