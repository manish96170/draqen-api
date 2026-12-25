package customers

import (
	"encoding/json"

	"github.com/google/uuid"
)

// AtomVisibilityManage is the permission of PATCH /customers/{id}/settings and its preview (F14 6.1; scopes customer, team, workspace).
const AtomVisibilityManage = "customer.visibility.manage"

// VisibilityRecomputeKind is the job queued by every saved visibility change (F14 8.10); its handler is F14-U-13b.
const VisibilityRecomputeKind = "customer.visibility_recompute"

// Visibility limits (RULE-51). The byte cap and the preview rate are settings; these are the recommended defaults (B93).
const (
	FilterSchemaVersion     = 1
	MaxFilterLeaves         = 20
	MaxFilterDepth          = 4
	DefaultMaxFilterBytes   = 16 << 10
	DefaultPreviewPerMinute = 10
	CostSlowRows            = 100000
	CostRefusedRows         = 1000000
	// PreviewCap bounds every preview count (LIMIT PreviewCap+1).
	PreviewCap = 100000
	// MaxFilterBytesCap clamps the MaxFilterBytes setting so a recompute payload (previous filter plus fields) stays under queue.MaxPayload.
	MaxFilterBytesCap = 28 << 10
	// DefaultMaxPlanCost is the planner total-cost ceiling (a settings-backed limit): rows alone miss an expensive plan on few rows.
	DefaultMaxPlanCost = 10e6
)

// Cost levels of a filter (RULE-51).
const (
	CostOK      = "ok"
	CostSlow    = "slow"
	CostRefused = "refused"
)

// SettingsPatch is CustomerSettingsPatch: an absent field is kept, a null one clears it (inherit). Filter holds the raw
// {schema_version, filter} document; a nil Val clears it.
type SettingsPatch struct {
	Ref             string // uuid or slug
	ExpectedVersion *int
	Mode            Field[*string]
	Filter          Field[json.RawMessage]
	HideLabelID     Field[*uuid.UUID]
	AssigneeDisplay Field[*string]
}

// FilterCost is the cost check of a filter: the planner's row estimate and the level it maps to.
type FilterCost struct {
	Level         string `json:"level"`
	EstimatedRows int64  `json:"estimated_rows"`
}

// SettingsResult is the answer of a save: the customer as getCustomer shows it, and the cost of a newly saved filter (nil when the filter did not change).
type SettingsResult struct {
	Customer   View
	FilterCost *FilterCost
}

// SettingsPreview is SettingsPreview of the contract. The counts are bounded by PreviewCap and cover only issues the actor may read.
type SettingsPreview struct {
	AffectedEstimate int        `json:"affected_estimate"`
	NewlyHidden      int        `json:"newly_hidden"`
	NewlyVisible     int        `json:"newly_visible"`
	MemberCount      int        `json:"member_count"`
	Capped           bool       `json:"capped"`
	FilterCost       FilterCost `json:"filter_cost"`
}

// VisibilityPayload is the payload of customer.visibility_recompute. Previous carries the settings before the change: the job needs both sides to find the
// issues whose visibility flipped, and nothing else records them.
type VisibilityPayload struct {
	CustomerID    uuid.UUID          `json:"customer_id"`
	FilterVersion int                `json:"filter_version"`
	Version       int                `json:"version"`
	Causes        []string           `json:"causes"`
	Previous      VisibilitySettings `json:"previous"`
}

// VisibilitySettings are the four per-customer settings.
type VisibilitySettings struct {
	Mode            *string         `json:"mode"`
	Filter          json.RawMessage `json:"filter"`
	HideLabelID     *uuid.UUID      `json:"hide_label_id"`
	AssigneeDisplay *string         `json:"assignee_display"`
}

// CustomerScope is the resolved visibility of one customer (RULE-49): the effective mode and the inputs of the predicate. Version is the customer row version.
type CustomerScope struct {
	Mode          string
	WorkspaceMode string // the workspace mode the Mode was resolved with: part of the cache validity
	FilterVersion int
	Version       int
	HideLabelID   *uuid.UUID
}
