package customers

import (
	"time"

	"github.com/google/uuid"
)

// Atoms of the tier and life operations (F14 6.1, contract customers.yaml).
const (
	AtomTierManage = "customer.tier.manage"
	AtomDelete     = "customer.delete"
)

const (
	MaxTierNameLen = 60
	MaxTierKeyLen  = 40
)

// TierRow is the stored tier. It never serializes: a response goes through TierView.
type TierRow struct {
	ID, WorkspaceID            uuid.UUID
	Key, Name, SortKey         string
	Color                      *string
	SLAPolicyID, SLACalendarID *uuid.UUID
	IsDefault                  bool
	ArchivedAt                 *time.Time
	Version                    int
	CreatedAt, UpdatedAt       time.Time
}

// TierView is the contract Tier: exactly these keys. customer_count is absent (not null) when the actor may not read customers.
type TierView struct {
	ID            uuid.UUID  `json:"id"`
	Key           string     `json:"key"`
	Name          string     `json:"name"`
	Color         *string    `json:"color"`
	SortKey       string     `json:"sort_key"`
	SLAPolicyID   *uuid.UUID `json:"sla_policy_id"`
	SLACalendarID *uuid.UUID `json:"sla_calendar_id"`
	IsDefault     bool       `json:"is_default"`
	CustomerCount *int       `json:"customer_count,omitempty"`
	ArchivedAt    *time.Time `json:"archived_at"`
	Version       int        `json:"version"`
}

// TierList is the body of listTiers.
type TierList struct {
	Nodes []TierView `json:"nodes"`
}

// TierInput is TierWrite. Ref names the tier of an update (uuid or key). A nil field is left as it is; the Fields tell absent from null.
type TierInput struct {
	Ref             string
	ExpectedVersion *int
	Key             *string
	Name            *string
	Color           Field[*string]
	SLAPolicy       Field[*uuid.UUID]
	SLACalendar     Field[*uuid.UUID]
	IsDefault       *bool
	BeforeID        *uuid.UUID
}

// ArchiveTierInput is archiveTier: MoveTo is move_customers_to, required while any customer row still names the tier.
type ArchiveTierInput struct {
	Ref    string
	MoveTo *uuid.UUID
}

func tierView(t TierRow, count *int) TierView {
	return TierView{ID: t.ID, Key: t.Key, Name: t.Name, Color: t.Color, SortKey: t.SortKey, SLAPolicyID: t.SLAPolicyID, SLACalendarID: t.SLACalendarID,
		IsDefault: t.IsDefault, CustomerCount: count, ArchivedAt: t.ArchivedAt, Version: t.Version}
}

func tierSnap(t TierRow) TierSnap {
	return TierSnap{ID: t.ID, Key: t.Key, Name: t.Name, Color: t.Color, SLAPolicyID: t.SLAPolicyID, SLACalendarID: t.SLACalendarID, IsDefault: t.IsDefault}
}
