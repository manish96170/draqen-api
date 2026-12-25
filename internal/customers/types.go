package customers

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Atoms of the contract (customers.yaml) and of F14 6.1.
const (
	AtomRead          = "customer.read"
	AtomOrgRead       = "customer.org.read"
	AtomCreate        = "customer.create"
	AtomEdit          = "customer.edit"
	AtomFinancialRead = "customer.financial.read"
	AtomFinancialEdit = "customer.financial.edit"
)

// LimitKey is the entitlement limit of RULE-6.
const LimitKey = "customers.max"

const (
	MaxNameLen      = 200
	MaxSlugLen      = 80
	MaxPlanLen      = 255
	MaxURLLen       = 2000
	MaxQueryLen     = 100
	DefaultPageSize = 50
	MaxPageSize     = 250
	DefaultCurrency = "USD"
	StatusProspect  = "prospect"
	StatusActive    = "active"
	StatusChurned   = "churned"
	StatusArchived  = "archived"
)

// Field is a patch value that tells "absent" from "null".
type Field[T any] struct {
	Set bool
	Val T
}

// Some is a Field that was sent.
func Some[T any](v T) Field[T] { return Field[T]{Set: true, Val: v} }

// RichText is the stored description: the editor document and its plain text.
type RichText struct {
	JSON json.RawMessage `json:"json,omitempty"`
	Text string          `json:"text,omitempty"`
}

// Customer is the stored row (every column the API reads). It never serializes: a response goes through View, which decides the financial keys.
type Customer struct {
	ID, WorkspaceID                              uuid.UUID
	Name, Slug, Status, Origin                   string
	TierID, OrganizationID, OwnerID              *uuid.UUID
	HideLabelID, SLAPolicyID, SLACalendarID      *uuid.UUID
	LogoFileID                                   *uuid.UUID
	MergedInto                                   *uuid.UUID
	Description                                  *RichText
	WebsiteURL, ContractPlan, OriginSource       *string
	ContractStart, ContractEnd                   *string // yyyy-mm-dd
	ARRCents, ARRBaseCents                       *int64
	ARRBaseFX                                    *string
	Currency, VisibilityMode, AssigneeDisplay    *string
	VisibilityFilter                             json.RawMessage
	HealthScore                                  *int
	HealthBand                                   *string
	HealthComputedAt, LastActivityAt, ArchivedAt *time.Time
	OpenIssueCount, BreachedOpenCount, Version   int
	VisibilityFilterVersion                      int
	CreatedAt, UpdatedAt                         time.Time
	// Domains are the customer's sender domains (customer_domains), sorted; filled by withDomains only where an event needs the CustomerSnap (events.md 247).
	Domains []string
}

// CreateInput is CustomerCreate. An empty Slug is derived from the name; an empty Status is active; a nil TierID takes the default tier.
type CreateInput struct {
	Name           string
	Slug           string
	Status         string
	TierID         *uuid.UUID
	OwnerID        *uuid.UUID
	OrganizationID *uuid.UUID
	Description    *RichText
	WebsiteURL     *string
	ContractPlan   *string
	ContractStart  *string
	ContractEnd    *string
	ARRCents       *int64
	Currency       *string
}

// UpdateInput is CustomerPatch. ExpectedVersion is optional (contract, RULE-7): nil skips the check, a value below 1 is refused.
type UpdateInput struct {
	Ref             string // uuid or slug
	ExpectedVersion *int
	Name            *string
	Slug            *string
	Status          *string
	Tier            Field[*uuid.UUID]
	Owner           Field[*uuid.UUID]
	Description     Field[*RichText]
	WebsiteURL      Field[*string]
	LogoFileID      Field[*uuid.UUID]
	ContractPlan    Field[*string]
	ContractStart   Field[*string]
	ContractEnd     Field[*string]
	ARRCents        Field[*int64]
	Currency        Field[*string]
	SLAPolicy       Field[*uuid.UUID]
	SLACalendar     Field[*uuid.UUID]
}

// ListQuery is the validated input of listCustomers; the filter AST of the contract is compiled to Filter by the handler (not built here).
type ListQuery struct {
	First           int
	After           string
	OrderBy         string // name (default), arr_base_cents, last_activity_at, open_issue_count, health_score, created_at
	OrderDir        string // asc (default) or desc
	IncludeArchived bool
	Count           bool
	Filter          Filter
}

// Filter is the part of the list filter language (F14 3.6) the store implements: status, tier, owner, health band and the name search q.
type Filter struct {
	Statuses    []string
	TierIDs     []uuid.UUID
	OwnerIDs    []uuid.UUID
	HealthBands []string
	Q           string
}

// CreateLockKey is the text of the transaction advisory lock that serializes the creators (and renamers) of one workspace: the limit count, the
// name and the slug are checked under it (the unique indexes stay the safety net).
func CreateLockKey(ws uuid.UUID) string { return "customers.create:" + ws.String() }
