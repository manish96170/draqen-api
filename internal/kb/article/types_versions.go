// kb:authoring

package article

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
)

// Page sizes of the version history (F13-KB-08): a list row carries no body, but the page is still bounded.
const (
	VersionsDefaultPage = 20
	VersionsMaxPage     = 100
)

// Version is KbVersion: what the authoring view of getKbArticle exposes of a version row. review_comment, review_hash, reviewed_human,
// source_version_id and workspace_id are not part of it. Body is nil in a list row.
type Version struct {
	ID                uuid.UUID
	VersionNo         int
	State             string
	Title             string
	Summary           *string
	Body              *Body
	Audience          kb.Audience
	CategoryID        *uuid.UUID
	AuthorID          *uuid.UUID
	ReviewerID        *uuid.UUID
	ReviewState       *string
	ChangeNote        *string
	MachineTranslated bool
	CreatedAt         time.Time
}

// VersionsQuery is listKbVersions. First 0 is the default page; After is the sealed cursor of the previous page.
type VersionsQuery struct {
	ID    uuid.UUID
	First int
	After string
}

// VersionPage is one keyset page of versions, newest first; EndCursor is empty when the page has no rows.
type VersionPage struct {
	Nodes     []Version
	HasNext   bool
	EndCursor string
}

// VersionQuery is getKbVersion.
type VersionQuery struct {
	ID        uuid.UUID
	VersionNo int
}

// DiffQuery is diffKbVersions: two versions of one article.
type DiffQuery struct {
	ID       uuid.UUID
	From, To int
}

// DiffChange is one changed block of KbDiff: added (After), removed (Before) or changed (both). BlockIndex counts the blocks of the
// "to" version for added and changed rows and of the "from" version for removed rows.
type DiffChange struct {
	Op         string
	BlockIndex int
	Before     json.RawMessage
	After      json.RawMessage
}

// DiffResult is KbDiff. Changes is never nil. SummaryChanged is additive to the contract.
type DiffResult struct {
	From, To       int
	TitleChanged   bool
	SummaryChanged bool
	Changes        []DiffChange
}

// RestoreVersionInput is restoreKbVersion: copy version VersionNo of article ID into a new working draft. ExpectedVersion is required and
// positive (RULE-11).
type RestoreVersionInput struct {
	ID              uuid.UUID
	VersionNo       int
	ExpectedVersion int
}
