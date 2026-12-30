package groups

import (
	"time"

	"github.com/google/uuid"
)

const (
	MemberInternal = "internal"
	MemberCustomer = "customer"
	MemberGuest    = "guest"

	SourceManual = "manual"
)

const (
	maxName     = 80
	maxDesc     = 500
	MaxBatch    = 200 // user ids per add and per create
	defaultPage = 50
	maxPage     = 200
)

// Group is the row of table groups with its live member count.
type Group struct {
	ID, WorkspaceID            uuid.UUID
	Name                       string
	Description, ExternalID    *string
	MemberType, Source         string
	CustomerID, OrganizationID *uuid.UUID
	SortKey                    string // lower(name) as the database computes it, the keyset sort value
	MemberCount                int
	ArchivedAt                 *time.Time
	CreatedAt, UpdatedAt       time.Time
	Version                    int
}

// CreateInput creates a manual group; UserIDs are its first members (at most MaxBatch). An empty MemberType is internal.
type CreateInput struct {
	Name        string
	Description *string
	MemberType  string
	CustomerID  *uuid.UUID
	UserIDs     []uuid.UUID
}

// UpdateInput patches name and description; nil fields stay, an empty description clears it.
type UpdateInput struct {
	ExpectedVersion   int
	Name, Description *string
}

// Cursor is the keyset position of the last row: the lower-cased name and the id. The HTTP slice seals it.
type Cursor struct {
	SortKey string
	ID      uuid.UUID
}

// ListQuery filters the group list; Limit is clamped to 1..200 (default 50).
type ListQuery struct {
	MemberType      string
	Q               string
	IncludeArchived bool
	After           *Cursor
	Limit           int
}

// Page is one keyset page; End is the cursor of the last node when HasNext.
type Page struct {
	Nodes   []Group
	HasNext bool
	End     *Cursor
}

// Member is one group_members row.
type Member struct {
	UserID     uuid.UUID
	MemberType string
	Source     string
	CreatedAt  time.Time
}

// MemberPage is one keyset page of members ordered by user id; After is the last user id of the previous page.
type MemberPage struct {
	Nodes   []Member
	HasNext bool
}

// MemberState is what the workspace knows of a user, read under a share lock before the user joins a group.
type MemberState struct {
	UserID             uuid.UUID
	MemberType, Status string
	OrganizationID     *uuid.UUID
}
