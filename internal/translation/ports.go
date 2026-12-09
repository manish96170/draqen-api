package translation

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/translation/glossary"
	"github.com/manish96170/draqen-api/internal/translation/providers"
)

// Access checks the actor's permission atom and the workspace entitlement (F24 8.2 step 1). It returns an apperr error.
type Access interface {
	Check(ctx context.Context, actor reqctx.Actor, atom string) error
}

// Settings is the translation_settings row the service reads (workspace singleton).
type Settings struct {
	Enabled         bool
	ExternalAllowed bool // RULE-22: false = only providers with Caps.LocalOnly receive text
	DetectLanguage  bool // RULE-27: false = no provider detection
	CacheIdleDays   int  // RULE-19: 0 switches the cache off
	MaxConcurrency  int  // calls in flight per request; 0 = 4
}

// Workspace is the workspace data the service reads: settings, enabled content languages (RULE-2) and team key prefixes (RULE-16).
type Workspace interface {
	Settings(ctx context.Context, ws uuid.UUID) (Settings, error)
	LanguageEnabled(ctx context.Context, ws uuid.UUID, lang string) (bool, error)
	TeamKeys(ctx context.Context, ws uuid.UUID) (map[string]struct{}, error)
}

// ActiveGlossary is the glossary set of one request (RULE-8): the automaton, the per-entry rules, the glossary versions that go into the
// cache key, and where each entry comes from (for the applied terms report). Meta may be nil.
type ActiveGlossary struct {
	Auto     *glossary.Automaton
	Rules    glossary.Rules
	Versions map[string]int
	Meta     map[uuid.UUID]EntryMeta
}

// EntryMeta says which glossary and scope an entry belongs to.
type EntryMeta struct {
	GlossaryID uuid.UUID
	Scope      string
}

// Glossaries loads the active glossaries for a content context; a nil Glossaries means none.
type Glossaries interface {
	Active(ctx context.Context, ws uuid.UUID, team, customer *uuid.UUID, source string) (ActiveGlossary, error)
}

// Chainer is one provider's call path (providers.Chain has it): privacy filter, breaker and retries stay inside.
type Chainer interface {
	Translate(ctx context.Context, in providers.Input) (providers.Result, error)
}

// ProviderRef is one enabled provider of the workspace. Budget.ID is the configured provider id (ledger and cache key); Chain reaches
// this provider only, so the service owns the fallback order and the caps between providers.
type ProviderRef struct {
	Name   string
	Kind   providers.Kind
	Engine string
	Caps   providers.Caps
	Budget Provider
	Chain  Chainer
	Detect func(ctx context.Context, texts []string) ([]providers.Detection, error)
}

// ProviderSource lists the enabled providers of a workspace in chain order (priority, then created_at).
type ProviderSource interface {
	Providers(ctx context.Context, ws uuid.UUID) ([]ProviderRef, error)
}

// CompletedEvent is the payload of translation.completed (catalogue 3.22). IdempotencyKey is tr:{target_id}:{target_lang}:{content_hash}.
type CompletedEvent struct {
	TargetType           string `json:"target_type"`
	TargetID             string `json:"target_id"`
	SourceLang           string `json:"source_lang"`
	TargetLang           string `json:"target_lang"`
	Provider             string `json:"provider"`
	Chars                int64  `json:"chars"`
	CacheHit             bool   `json:"cache_hit"`
	GlossaryTermsApplied int    `json:"glossary_terms_applied"`
	IdempotencyKey       string `json:"-"`
}

// FailedEvent is the payload of translation.failed. It never carries text.
type FailedEvent struct {
	TargetType string `json:"target_type"`
	TargetID   string `json:"target_id"`
	Provider   string `json:"provider"`
	ErrorCode  string `json:"error_code"`
}

// Events stages the two translation events (an outbox write in the real adapter). A nil Events emits nothing.
type Events interface {
	Completed(ctx context.Context, ws uuid.UUID, e CompletedEvent) error
	Failed(ctx context.Context, ws uuid.UUID, e FailedEvent) error
}

// ContentLoader loads stored content for translation. Load MUST apply the owner's visibility predicate for the actor and return
// ErrNotFound or ErrForbidden accordingly (the translate endpoint never accepts text for stored content).
type ContentLoader interface {
	Kind() string // comment, issue, kb_article, document
	Load(ctx context.Context, actor reqctx.Actor, id uuid.UUID, field string) (Content, error)
}

// Content is loaded content. Doc is the JSON of the rich text doc node; when it is empty, Text is translated as plain text.
type Content struct {
	Doc        []byte
	Text       string
	SourceLang string
	TeamID     *uuid.UUID
	CustomerID *uuid.UUID
	Version    int
	Visibility string
}
