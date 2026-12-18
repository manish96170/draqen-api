// kb:authoring

package category

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
)

// Authorization atoms of the contract (kb.yaml): writes need AtomManage, the list needs AtomRead.
const (
	AtomManage = "kb.category.manage"
	AtomRead   = "kb.read"
)

// Limits of the category operations.
const (
	MaxPathRetries           = 3   // retries after a unique violation on the path index, then SlugTaken
	MaxCategoriesPerLanguage = 500 // RULE-16: categories per workspace per language; the unpaginated tree can never exceed it
	MaxIconLen               = 40
	MaxSuffix                = 1000 // highest -N tried on a path collision (RULE-16 allows 500 categories per language, plus headroom)
	MaxExplicitSlugLen       = 60   // KbCategoryCreate.slug maxLength
)

// Field is a patch value that tells "absent" from "null": Set is false when the client did not send the key.
type Field[T any] struct {
	Set bool
	Val T
}

// Some is a Field that was sent.
func Some[T any](v T) Field[T] { return Field[T]{Set: true, Val: v} }

// CreateInput is KbCategoryCreate. An empty Slug is derived from Name, an empty Language is the parent's, else the workspace default.
type CreateInput struct {
	Name               string
	Description, Icon  *string
	Slug               string
	ParentID           *uuid.UUID
	Language           string
	Audience           kb.Audience
	TranslationGroupID *uuid.UUID
}

// UpdateInput is KbCategoryUpdate; nil pointers and unset fields are left alone.
type UpdateInput struct {
	ID                uuid.UUID
	ExpectedVersion   int
	Name, Slug        *string
	Description, Icon Field[*string]
	Audience          *kb.Audience
}

// MoveInput reparents and/or reorders. BeforeID and AfterID name a sibling under the target parent; the sort key is computed here.
type MoveInput struct {
	ID              uuid.UUID
	ExpectedVersion int
	Parent          Field[*uuid.UUID]
	BeforeID        *uuid.UUID
	AfterID         *uuid.UUID
}

// DeleteInput deletes one empty category; ExpectedVersion 0 skips the version check.
type DeleteInput struct {
	ID              uuid.UUID
	ExpectedVersion int
}

// ListQuery is listKbCategories: Language empty means the viewer's languages, ExcludeEmpty is include_empty=false.
type ListQuery struct {
	Language     string
	Audience     kb.Audience
	ExcludeEmpty bool
}

// ChainNode is one category of an ancestor chain with its own audience.
type ChainNode struct {
	ID       uuid.UUID
	Audience kb.Audience
	Hidden   bool // archived or deleted: no customer reads the category or anything below it (visibility rowOK)
}

// SubNode is a row below a category with its parent; deleted and archived rows have Hidden set.
type SubNode struct {
	ChainNode
	Parent uuid.UUID
}

// Node is a category as the path planner sees it.
type Node struct {
	ID    uuid.UUID
	Path  string
	Depth int
}

// Change is the planned new path and depth of one category of a rewritten subtree.
type Change struct {
	ID                 uuid.UUID
	OldPath, NewPath   string
	OldDepth, NewDepth int
}
