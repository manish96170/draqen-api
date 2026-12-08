package glossary

import (
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

// Action is what a glossary entry does with a matched term (F24 RULE-11).
type Action uint8

// Action values. The zero value keeps the term, so an entry without a rule is never rewritten.
const (
	ActionKeep Action = iota
	ActionReplace
)

// Rule is the translation side of one entry: the Entry of the automaton is the matching view only.
type Rule struct {
	Action       Action
	Replacements map[string]string // target language -> term, inserted verbatim
}

// Rules maps an entry ID to its Rule.
type Rules map[uuid.UUID]Rule

// Status of an applied term (F24 RULE-11, RULE-14).
const (
	StatusKeep         = "keep"
	StatusReplace      = "replace"
	StatusKeepFallback = "keep_fallback"
	StatusDroppedRetry = "dropped_retry"
)

// Limits (proposals awaiting owner, like the other F24 limits).
const (
	MaxReplacementBytes = 4096 // a longer replacement is not inserted: keep_fallback
	MaxBlockedSpans     = 20000
	MaxRunPieces        = 200 // text pieces of one block translated per run
)

// Token is one glossary placeholder (g<N>) of a Protected text. Insert is what Restore writes (a replacement is
// escaped in XML mode, Original is the escaped source text); Replacement is the raw target term of status replace.
type Token struct {
	ID          string
	N           int
	EntryID     uuid.UUID
	Original    string
	Insert      string
	Replacement string
	Status      string
}

// Protected is a block string whose glossary matches were replaced by g tokens, with what Restore needs.
type Protected struct {
	Text   string
	Tokens map[string]Token
	Block  segment.Block
	Mode   segment.Mode
}

// AppliedTerm reports one glossary term of a restored text (F24 8.2 step 9).
type AppliedTerm struct {
	EntryID uuid.UUID
	Status  string
	Source  string // the matched source text
	Target  string // the inserted term, status replace only
}

// Errors of Protect and the driver. A failure of a segment is an Outcome, not one of these.
var (
	ErrCollision    = errors.New("glossary: block tokens do not match its atoms and runs")
	ErrTooManyBlock = errors.New("glossary: too many protected spans in one block")
	ErrNoTranslator = errors.New("glossary: nil translator")
	ErrProvider     = errors.New("glossary: provider call failed")
)

// Codes of Problem. Segment codes (placeholder_*) are reused for p and r tokens.
const (
	CodeGlossaryMissing    = "glossary_token_missing"
	CodeGlossaryDuplicated = "glossary_token_duplicated"
	CodeGlossaryUnknown    = "glossary_token_unknown"
	CodeGlossaryMalformed  = "glossary_token_malformed"
	CodeScanLimit          = "placeholder_scan_limit"
)

const maxProblems = 100

// Problem is one defect of a translated text; ID names the placeholder.
type Problem struct{ Code, ID string }

// Error is the damage Restore found: Problems lists the glossary and the structural (p, r) defects.
type Error struct{ Problems []Problem }

func (e *Error) Error() string {
	if len(e.Problems) == 0 {
		return "glossary: placeholder damage"
	}
	return "glossary: " + e.Problems[0].Code + " " + e.Problems[0].ID
}

// Code is the code of the first problem.
func (e *Error) Code() string {
	if len(e.Problems) == 0 {
		return ""
	}
	return e.Problems[0].Code
}

// GlossaryIDs returns the ids of the damaged glossary tokens, in order.
func (e *Error) GlossaryIDs() []string {
	var out []string
	for _, p := range e.Problems {
		if strings.HasPrefix(p.Code, "glossary_") && p.ID != "" {
			out = append(out, p.ID)
		}
	}
	return out
}

// Structural reports damage to a p or r token (anything but a glossary token).
func (e *Error) Structural() bool {
	for _, p := range e.Problems {
		if !strings.HasPrefix(p.Code, "glossary_") {
			return true
		}
	}
	return false
}
