// kb:authoring

package article

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
)

// Authorization atoms of the contract (kb.yaml).
const (
	AtomAuthor       = "kb.author"
	AtomPublish      = "kb.publish"
	AtomReview       = "kb.review"
	AtomDelete       = "kb.delete"
	AtomRead         = "kb.read"
	AtomReadInternal = "kb.read.internal"
)

// Limits of RULE-16, of the list and of the trash (RULE-12).
const (
	MaxTitleLen     = 200
	MaxSummaryLen   = 300
	MaxTags         = 20
	MaxTagLen       = 40
	MaxBodyBytes    = 1 << 20 // body_json, serialized
	MaxImages       = 30
	MaxLanguageLen  = 35
	DefaultPageSize = 50
	MaxPageSize     = 250
	MaxQueryLen     = 100
	MaxSuffix       = 1000 // highest -N tried on a slug collision
	MaxSlugRetries  = 3    // retries after a unique violation of the slug index, then SlugTaken
	TrashDays       = 90
)

// Field is a patch value that tells "absent" from "null".
type Field[T any] struct {
	Set bool
	Val T
}

// Some is a Field that was sent.
func Some[T any](v T) Field[T] { return Field[T]{Set: true, Val: v} }

// CreateInput is KbArticleCreate. Body is the editor document root; an empty Slug is derived from the title, an empty Language is the
// workspace default (RULE-1), an empty Audience is internal.
type CreateInput struct {
	Title              string
	Summary            *string
	Body               json.RawMessage
	Language           string
	CategoryID         *uuid.UUID
	Audience           kb.Audience
	Slug               string
	Tags               []string
	OwnerID            *uuid.UUID
	TranslationGroupID *uuid.UUID
}

// UpdateInput is KbArticleUpdate. ExpectedVersion is required (RULE-11). Title, Summary and Body are the draft content; the other fields
// are metadata. Unset fields are left alone.
type UpdateInput struct {
	ID              uuid.UUID
	ExpectedVersion int
	Title           *string
	Summary         Field[*string]
	Body            json.RawMessage
	Category        Field[*uuid.UUID]
	Audience        *kb.Audience
	Slug            *string
	Tags            Field[[]string]
	Owner           Field[*uuid.UUID]
	ReviewDue       Field[*time.Time]
}

// DeleteInput deletes (soft) one article; ExpectedVersion is required (RULE-11).
type DeleteInput struct {
	ID              uuid.UUID
	ExpectedVersion int
}

// RestoreInput restores a deleted article; Slug is the new slug after a slug_taken answer. ExpectedVersion 0 skips the check (the contract
// body has no such field).
type RestoreInput struct {
	ID              uuid.UUID
	Slug            string
	ExpectedVersion int
}

// Body is rich text: the canonical envelope {schema, doc} and its plain text.
type Body struct {
	JSON json.RawMessage `json:"json"`
	Text string          `json:"text"`
}

// ChainNode is one category of an ancestor chain, root first; the last node is the category itself.
type ChainNode struct {
	ID       uuid.UUID
	Audience kb.Audience
	Hidden   bool // archived or deleted: no customer reads the category or anything below it (visibility rowOK)
	Deleted  bool
	Path     string
	Language string
}

// Peek is what an article transaction reads before it takes any lock: the category to lock and the language of the slug lock.
type Peek struct {
	CategoryID *uuid.UUID
	Language   string
	Audience   kb.Audience
}
