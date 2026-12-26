package teams

import (
	"time"

	"github.com/google/uuid"
)

// Team is the row of table teams without the workflow link (module workflow owns that column).
type Team struct {
	ID, WorkspaceID                    uuid.UUID
	Key, Name, SortKey                 string
	Description, Icon, Color           *string
	IsPrivate                          bool
	ParentTeamID, OrganizationID       *uuid.UUID
	KeyLockedAt, ArchivedAt, DeletedAt *time.Time
	CreatedByID                        *uuid.UUID
	CreatedAt, UpdatedAt               time.Time
	Version                            int
}

// CreateInput creates a team; the key is upper-cased and validated (RULE-6).
type CreateInput struct {
	Key, Name                    string
	Description, Icon, Color     *string
	IsPrivate                    bool
	ParentTeamID, OrganizationID *uuid.UUID
}

// UpdateInput patches a team; nil fields stay. Reparent, privacy and archive belong to F03-10.
type UpdateInput struct {
	ExpectedVersion   int
	Key               *string
	ConfirmKeyChange  bool
	Name, Description *string
	Icon, Color       *string
}

// KeyImpact is what a confirmed key change affects (extensions of key_change_requires_confirmation).
type KeyImpact struct {
	TeamID               uuid.UUID
	FromKey, ToKey       string
	Locked               bool
	RedirectedIssueCount int64
	AliasCount           int
}

// NewTeam is the insert input after validation.
type NewTeam struct {
	Team
}

// MaxAliases is the number of retired keys one team keeps (RULE-7); the next change answers ErrAliasLimit.
const MaxAliases = 20

const (
	maxName = 80
	maxText = 2000
	maxMeta = 64
)
