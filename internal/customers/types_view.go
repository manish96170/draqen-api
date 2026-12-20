package customers

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Money is the contract Money object.
type Money struct {
	Cents    int64  `json:"cents"`
	Currency string `json:"currency"`
}

// baseJSON holds the keys every staff reader gets. It has NO financial key, so the stripped view cannot serialize one (by type, not by zero value).
type baseJSON struct {
	ID                uuid.UUID       `json:"id"`
	Name              string          `json:"name"`
	Slug              string          `json:"slug"`
	Status            string          `json:"status"`
	TierID            *uuid.UUID      `json:"tier_id"`
	OrganizationID    *uuid.UUID      `json:"organization_id"`
	OwnerID           *uuid.UUID      `json:"owner_id"`
	Description       *RichText       `json:"description,omitempty"`
	WebsiteURL        *string         `json:"website_url"`
	VisibilityMode    *string         `json:"visibility_mode"`
	VisibilityFilter  json.RawMessage `json:"visibility_filter"`
	HideLabelID       *uuid.UUID      `json:"hide_label_id"`
	AssigneeDisplay   *string         `json:"assignee_display"`
	SLAPolicyID       *uuid.UUID      `json:"sla_policy_id"`
	SLACalendarID     *uuid.UUID      `json:"sla_calendar_id"`
	HealthScore       *int            `json:"health_score"`
	HealthBand        *string         `json:"health_band"`
	HealthComputedAt  *time.Time      `json:"health_computed_at"`
	OpenIssueCount    int             `json:"open_issue_count"`
	BreachedOpenCount int             `json:"breached_open_count"`
	LastActivityAt    *time.Time      `json:"last_activity_at"`
	MergedInto        *uuid.UUID      `json:"merged_into_customer_id"`
	Origin            string          `json:"origin"`
	OriginSource      *string         `json:"origin_source"`
	Version           int             `json:"version"`
	ArchivedAt        *time.Time      `json:"archived_at"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`
}

// finJSON are the keys that need customer.financial.read: arr, arr_base and the contract_* fields (RULE-3).
type finJSON struct {
	ARR           *Money  `json:"arr"`
	ARRBase       *Money  `json:"arr_base"`
	ContractPlan  *string `json:"contract_plan"`
	ContractStart *string `json:"contract_start"`
	ContractEnd   *string `json:"contract_end"`
}

// View is the response form of a customer: the stripped view (fin nil) or the view with financial fields. It marshals through one of two
// distinct structs, so the financial keys are absent from the stripped JSON, never null. It holds no financial value when stripped.
type View struct {
	base baseJSON
	fin  *finJSON
	ack  bool
}

// ID, Version, Name and Slug read the view without serializing it.
func (v View) ID() uuid.UUID { return v.base.ID }
func (v View) Version() int  { return v.base.Version }
func (v View) Name() string  { return v.base.Name }
func (v View) Slug() string  { return v.base.Slug }

// Financial reports whether the view carries the financial keys.
func (v View) Financial() bool { return v.fin != nil }

// Ack is the response of a write to an actor who may not read the customer (GET would refuse it): the id and the new version only.
func Ack(c Customer) View { return View{base: baseJSON{ID: c.ID, Version: c.Version}, ack: true} }

// Acknowledged reports whether the view is the minimal acknowledgement of a write.
func (v View) Acknowledged() bool { return v.ack }

func (v View) MarshalJSON() ([]byte, error) {
	if v.ack {
		return json.Marshal(struct {
			ID      uuid.UUID `json:"id"`
			Version int       `json:"version"`
		}{v.base.ID, v.base.Version})
	}
	if v.fin == nil {
		return json.Marshal(v.base)
	}
	return json.Marshal(struct {
		baseJSON
		finJSON
	}{v.base, *v.fin})
}

// Project builds the view of a stored customer. financial adds arr, arr_base and contract_*; base is the workspace currency of arr_base.
func Project(c Customer, financial bool, base string) View {
	v := View{base: baseJSON{ID: c.ID, Name: c.Name, Slug: c.Slug, Status: c.Status, TierID: c.TierID, OrganizationID: c.OrganizationID, OwnerID: c.OwnerID,
		Description: c.Description, WebsiteURL: c.WebsiteURL, VisibilityMode: c.VisibilityMode, VisibilityFilter: c.VisibilityFilter, HideLabelID: c.HideLabelID,
		AssigneeDisplay: c.AssigneeDisplay, SLAPolicyID: c.SLAPolicyID, SLACalendarID: c.SLACalendarID, HealthScore: c.HealthScore, HealthBand: c.HealthBand,
		HealthComputedAt: c.HealthComputedAt, OpenIssueCount: c.OpenIssueCount, BreachedOpenCount: c.BreachedOpenCount, LastActivityAt: c.LastActivityAt,
		MergedInto: c.MergedInto, Origin: c.Origin, OriginSource: c.OriginSource, Version: c.Version, ArchivedAt: c.ArchivedAt, CreatedAt: c.CreatedAt,
		UpdatedAt: c.UpdatedAt}}
	if !financial {
		return v
	}
	f := finJSON{ContractPlan: c.ContractPlan, ContractStart: c.ContractStart, ContractEnd: c.ContractEnd}
	if c.ARRCents != nil && c.Currency != nil {
		f.ARR = &Money{Cents: *c.ARRCents, Currency: *c.Currency}
	}
	if c.ARRBaseCents != nil {
		f.ARRBase = &Money{Cents: *c.ARRBaseCents, Currency: base}
	}
	v.fin = &f
	return v
}

// PageInfo is common.yaml PageInfo.
type PageInfo struct {
	HasNextPage bool    `json:"has_next_page"`
	EndCursor   *string `json:"end_cursor"`
}

// Page is CustomerPage.
type Page struct {
	Nodes      []View   `json:"nodes"`
	PageInfo   PageInfo `json:"page_info"`
	TotalCount *int     `json:"total_count,omitempty"`
	// TotalCountCapped is true when the count stopped at CountCap (RULE-72). The contract page schema has no such key yet (OWNER).
	TotalCountCapped bool `json:"total_count_capped,omitempty"`
}
