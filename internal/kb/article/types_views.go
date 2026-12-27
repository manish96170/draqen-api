// kb:authoring

package article

import (
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
)

// Draft is a version row of an article; the working draft is the one draft_version_id points to (RULE-2).
type Draft struct {
	VersionID, ArticleID uuid.UUID
	WorkspaceID          uuid.UUID
	VersionNo            int
	State                string
	ReviewState          *string
	ReviewComment        *string
	ReviewerID           *uuid.UUID
	AuthorID             *uuid.UUID
	ChangeNote           *string
	Title                string
	Summary              *string
	Body                 Body
	CategoryID           *uuid.UUID
	Audience             kb.Audience
	MachineTranslated    bool
	ReviewedHuman        bool
	CreatedAt            time.Time
	// ReviewCurrent is true when review_hash still equals the md5 of the content (RULE-10), computed by the database.
	ReviewCurrent bool
}

// TranslationRef is a published, visible sibling of an article (RULE-27).
type TranslationRef struct {
	ArticleID uuid.UUID `json:"article_id"`
	Language  string    `json:"language"`
	Status    string    `json:"status"`
	Title     string    `json:"title"`
	Path      string    `json:"path"`
}

// Article is an article head with its working draft. Body is the published content (empty before the first publish); Draft is the working
// draft, nil when none. For view=draft the caller reads Draft.
type Article struct {
	kb.Article
	CategoryPath             string
	Path                     string
	CreatedByID, OwnerID     *uuid.UUID
	ArchivedAt               *time.Time
	ReviewDueAt              *time.Time
	ScheduledPublishAt       *time.Time
	IsMachineTranslatedDraft bool
	ViewCount                int64
	HelpfulYes, HelpfulNo    int
	ETag                     string
	PublishedVersionID       *uuid.UUID
	DraftVersionID           *uuid.UUID
	Body                     Body
	Draft                    *Draft
	ResolvedLanguage         string
	Translations             []TranslationRef
	Scopes                   []ScopeView // audience_scopes with labels; only an answer of SetScopes sets it (scopesLoaded)
	scopesLoaded             bool
	readerView               bool // set by Project for a viewer who cannot read internal content: the JSON has the reader keys only
}

// Summary is one row of the list (KbArticleSummary).
type Summary struct {
	ID, WorkspaceID uuid.UUID
	Title           string
	Summary         *string
	Slug, Path      string
	Language        string
	Audience        kb.Audience
	Status          kb.Status
	CategoryID      *uuid.UUID
	Tags            []string
	PublishedAt     *time.Time
	UpdatedAt       time.Time
	Version         int
	OwnerID         *uuid.UUID
	ReviewDueAt     *time.Time
	ViewCount       int64
	HelpfulYes      int
	HelpfulNo       int
	readerRow       bool // a list row of a viewer who is not an author: no version, owner, review date or counts
}

// Page is one keyset page; EndCursor is empty when the page has no rows.
type Page struct {
	Nodes     []Summary
	HasNext   bool
	EndCursor string
}

// GetQuery is getKbArticle. View is "published" (default) or "draft". An explicit Language resolves the sibling translation (RULE-27).
type GetQuery struct {
	ID       uuid.UUID
	View     string
	Language string
}

// ListQuery is listKbArticles; the field names are the query parameters of the contract. First 0 is the default page size.
type ListQuery struct {
	First              int
	After              string
	OrderBy            string
	Statuses           []kb.Status
	DraftState         string
	Audience           kb.Audience
	CategoryID         *uuid.UUID
	Language           string
	OwnerID            *uuid.UUID
	Tag                string
	ReviewDue          string
	TranslationGroupID *uuid.UUID
	NeedsTranslationTo string
	StaleTranslation   bool
	Q                  string
	IncludeDeleted     bool
}
