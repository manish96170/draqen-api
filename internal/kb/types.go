package kb

import (
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/visibility"
)

// File name: the small-files lint only allows handler_*, service_*, repo_*, types, errors, ports and doc in a module, so the model of
// F13 8.1 (`model.go`) lives in types.go.

// Viewer is the reader of an audience-filtered query (F13 2.2); the implementation is in package visibility so that the predicate can
// use it without importing kb.
type Viewer = visibility.Viewer

// Audience is kb_articles.audience and kb_categories.audience.
type Audience string

const (
	AudiencePublic    Audience = "public"
	AudienceCustomers Audience = "customers"
	AudienceInternal  Audience = "internal"
)

// Valid reports whether a is one of the three audiences.
func (a Audience) Valid() bool {
	return a == AudiencePublic || a == AudienceCustomers || a == AudienceInternal
}

// Status is kb_articles.status.
type Status string

const (
	StatusDraft     Status = "draft"
	StatusInReview  Status = "in_review"
	StatusPublished Status = "published"
	StatusArchived  Status = "archived"
)

// ScopeType is kb_audience_scopes.scope_type; TargetType is kb_audience_scopes.target_type.
type ScopeType string

const (
	ScopeCustomer ScopeType = "customer"
	ScopeTier     ScopeType = "tier"
)

type TargetType string

const (
	TargetArticle  TargetType = "article"
	TargetCategory TargetType = "category"
)

// Limits of F13 (RULE-1, RULE-14, RULE-15, RULE-16).
const (
	MaxSlugLen       = 80
	MaxCategoryDepth = 3
	MaxNameLen       = 120
	MaxDescLen       = 500
	MaxScopes        = 100
)

// Scope is one kb_audience_scopes row: the target is visible to the customer or tier ScopeID (RULE-3).
type Scope struct {
	ID         uuid.UUID
	TargetType TargetType
	TargetID   uuid.UUID
	ScopeType  ScopeType
	ScopeID    uuid.UUID
}

// Category is a kb_categories row. Path is the slash-joined slug chain without a language prefix, unique per (workspace, language)
// among live rows.
type Category struct {
	ID, WorkspaceID    uuid.UUID
	ParentID           *uuid.UUID
	TranslationGroupID *uuid.UUID
	Slug, Language     string
	Name               string
	Description, Icon  *string
	Audience           Audience
	SortKey, Path      string
	Depth              int
	ArticleCount       int
	Version            int
	ArchivedAt         *time.Time
	DeletedAt          *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// Article is the head row of kb_articles without body and search columns.
type Article struct {
	ID, WorkspaceID    uuid.UUID
	CategoryID         *uuid.UUID
	TranslationGroupID uuid.UUID
	Language, Slug     string
	Audience           Audience
	Status             Status
	Title              string
	Summary            *string
	Tags               []string
	Version            int
	PublishedAt        *time.Time
	DeletedAt          *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}
