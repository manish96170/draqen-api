package customers

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Atoms and limits of requests, links and demand (F14 6.1, RULE-23 to RULE-29).
const (
	AtomRequestCreate = "customer_request.create"
	AtomRequestEdit   = "customer_request.edit"
	AtomRequestDelete = "customer_request.delete"
	AtomRequestLink   = "customer_request.link"
	AtomIssueUpdate   = "issue.update"

	MaxRequestIssues  = 50
	MaxIssueRequests  = 2000
	MaxRequestTitle   = 200
	RestoreWindow     = 30 * 24 * time.Hour
	DemandBatchSize   = 2000
	TopDefaultLimit   = 10
	TopMaxLimit       = 50
	DemandRetryPasses = 2
)

var requestSources = map[string]bool{"manual": true, "email": true, "call": true, "slack": true, "api": true, "portal": true, "import": true}

// RequestRow is the stored request. It never serializes: a response goes through Request.
type RequestRow struct {
	ID, WorkspaceID, CustomerID uuid.UUID
	ContactID, CreatedByID      *uuid.UUID
	Source, BodyText, State     string
	SourceRef, Title            *string
	BodyJSON                    json.RawMessage
	NeedsPriority               *int
	CreatedByType               string
	DeletedAt                   *time.Time
	CreatedAt, UpdatedAt        time.Time
	Version                     int
}

// LinkedIssue is one visible linked issue of a request.
type LinkedIssue struct {
	ID             uuid.UUID `json:"id"`
	Identifier     string    `json:"identifier"`
	Title          string    `json:"title"`
	StatusCategory string    `json:"status_category"`
}

// Request is the contract Request: exactly these keys.
type Request struct {
	ID              uuid.UUID      `json:"id"`
	CustomerID      uuid.UUID      `json:"customer_id"`
	ContactID       *uuid.UUID     `json:"contact_id"`
	Source          string         `json:"source"`
	SourceRef       *string        `json:"source_ref"`
	Title           *string        `json:"title"`
	Body            NoteBody       `json:"body"`
	State           string         `json:"state"`
	NeedsPriority   *int           `json:"needs_priority"`
	LinkedIssues    []LinkedIssue  `json:"linked_issues"`
	CreatedBy       map[string]any `json:"created_by"`
	CreatedAt       time.Time      `json:"created_at"`
	Version         int            `json:"version"`
	minimalCustomer bool           // create only: the minimal view also names the customer
	minimal         bool           // a write response for an actor without customer_request.read: serialized as RequestWriteResult (no object keys)
}

// requestMinimal is the contract RequestWriteResult for a writer who may not read: id and version, and customer_id only on create (the creator named it).
type requestMinimal struct {
	ID         uuid.UUID  `json:"id"`
	Version    int        `json:"version"`
	CustomerID *uuid.UUID `json:"customer_id,omitempty"`
}

type requestFull Request

// MarshalJSON writes the full Request, or the minimal RequestWriteResult of a write response the actor may not read.
func (r Request) MarshalJSON() ([]byte, error) {
	if r.minimal {
		m := requestMinimal{ID: r.ID, Version: r.Version}
		if r.minimalCustomer {
			m.CustomerID = &r.CustomerID
		}
		return json.Marshal(m)
	}
	return json.Marshal(requestFull(r))
}

// RequestPage is the contract RequestPage.
type RequestPage struct {
	Nodes    []Request `json:"nodes"`
	PageInfo PageInfo  `json:"page_info"`
}

// RequestCreate is createCustomerRequest. CustomerRef is a uuid or slug.
type RequestCreate struct {
	CustomerRef   string
	ContactID     *uuid.UUID
	Source        string
	SourceRef     *string
	Title         *string
	Body          *RichText
	NeedsPriority *int
	IssueIDs      []string
}

// RequestUpdate is updateCustomerRequest. customer_id is not patchable (RULE-23): the type has no field for it.
type RequestUpdate struct {
	ID              uuid.UUID
	ContactID       Field[*uuid.UUID]
	Title           Field[*string]
	Body            *RichText
	State           *string
	NeedsPriority   Field[*int]
	ExpectedVersion *int
}

// RequestListQuery is listCustomerRequests and listCustomerRequestsForCustomer.
type RequestListQuery struct {
	CustomerRef, State, Source, Q, After string
	IssueID                              *uuid.UUID
	Unlinked                             bool
	First                                int
}

// DemandBase is the demand of an issue without revenue (no financial key by type).
type DemandBase struct {
	RequestCount  int `json:"request_count"`
	CustomerCount int `json:"customer_count"`
}

// DemandFin adds the revenue (customer.financial.read only).
type DemandFin struct {
	DemandBase
	Revenue Money `json:"revenue"`
}

// LinkResult is the contract LinkResult; Demand is a DemandBase or a DemandFin by the reader's grant.
type LinkResult struct {
	Success bool `json:"success"`
	Demand  any  `json:"demand,omitempty"` // absent for a caller without an unrestricted request-read plan
}

// TopNode is one ranked issue; Demand is DemandBase or DemandFin.
type TopNode struct {
	IssueID        uuid.UUID `json:"issue_id"`
	Identifier     string    `json:"identifier"`
	Title          string    `json:"title"`
	StatusCategory string    `json:"status_category"`
	Demand         any       `json:"demand"`
}

// TopRequested is the contract TopRequested. hidden_count is absent at launch (F14 6.4, R2-S11).
type TopRequested struct {
	Currency  string    `json:"currency"`
	FXVersion *string   `json:"fx_version,omitempty"`
	Nodes     []TopNode `json:"nodes"`
}

// TopQuery is topRequested: By is customers, requests or revenue.
type TopQuery struct {
	By              string
	TeamID, Project uuid.UUID
	Limit           int
}

// DemandRow is the demand of one issue as stored.
type DemandRow struct {
	Requests, Customers int
	Revenue             int64
}

// IssueInfo is what the IssueAccess port tells about a visible issue.
type IssueInfo struct{ ID, TeamID uuid.UUID }

// DemandTouch is what a merge or move event means for the demand: the pair to move links between, and issues to recompute.
type DemandTouch struct {
	Merge          bool
	Source, Target uuid.UUID
	Recompute      []uuid.UUID
}

// TopRow is one ranked issue as stored.
type TopRow struct {
	ID, TeamID                  uuid.UUID
	Number                      int64
	Title, StatusCategory, Team string
	Demand                      DemandRow
}
