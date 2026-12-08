package glossary

import (
	"context"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

// Translator is the one call the driver needs from a provider (F24-05 defines the real interface and adapts to this
// one). It translates one protected text; the text holds only the tokens of the markup mode in Request.
type Translator interface {
	Translate(ctx context.Context, text string, req Request) (string, error)
}

// Request describes one provider call. Attempt is 0 for the first call of a segment and 1 for the retry; PerRun is
// true when the retry sends one run (the text between two tokens) at a time.
type Request struct {
	Source, Target string
	Mode           segment.Mode
	Attempt        int
	PerRun         bool
}

// Input is one segment to translate. Block comes from segment.Extract or ExtractText; Auto may be nil.
type Input struct {
	Block          segment.Block
	Source, Target string
	Mode           segment.Mode
	Auto           *Automaton
	Rules          Rules
}

// Failure reasons of an Outcome (stable codes for logs and the segment_failed marker).
const (
	ReasonDamaged   = "placeholder_damaged"
	ReasonEmpty     = "segment_empty_translation"
	ReasonCollision = "segment_token_collision"
	ReasonTooMany   = "glossary_too_many_candidates"
	ReasonTooBig    = "segment_too_large"
	ReasonRunLimit  = "segment_too_many_runs"
)

// MaxAttempts is the bound of F24 RULE-14: the first try and one retry.
const MaxAttempts = 2

// Outcome is the result of TranslateSegment. When Failed is true Text is the block's own Source (tokens included,
// ready for segment.Rebuild) and the caller flags the segment as segment_failed (RULE-14). GlossaryApplied is false
// when a term was dropped by the retry or the segment failed; the caller caches such outcomes with that flag so the
// same text is not retried until the glossary version changes (RULE-15). Skipped is true when the provider was not
// called because nothing but tokens and white space was left (RULE-11).
type Outcome struct {
	Text            string
	Applied         []AppliedTerm
	GlossaryApplied bool
	Failed          bool
	Reason          string
	Skipped         bool
	Calls           int
}
