package glossary

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Scope ranks a glossary scope for tie-breaks (RULE-9): lower wins.
type Scope uint8

// Scope values, ordered by rank.
const (
	ScopeCustomer Scope = iota
	ScopeTeam
	ScopeWorkspace
)

// Mode is the entry match mode; its value is the mode rank of RULE-9 (lower wins).
type Mode uint8

// Mode values, ordered by rank.
const (
	ModeExact Mode = iota
	ModeWord
	ModeCaseInsensitive
	ModeRegex
)

// Limits. All are proposals (open owner question O6 of F24-02).
const (
	MaxEntries      = 250_000 // 50 glossaries x 5 000 entries (RULE-35)
	MaxTermRunes    = 500
	MaxRegexRunes   = 200 // RULE-10
	MaxRegexEntries = 100
	MaxCandidates   = 250_000               // distinct candidate spans per Match call; also 8 per rune + 64
	BudgetDuration  = 50 * time.Millisecond // RULE-10
	budgetTextSize  = 10 * 1024
)

// Entry is the matching view of one glossary entry. For ModeRegex, Term is
// the RE2 pattern; otherwise it is the literal source term.
type Entry struct {
	ID       uuid.UUID
	Scope    Scope
	Mode     Mode
	Priority int // lower wins inside a scope
	Term     string
}

// Span is a half-open byte range of the matched text.
type Span struct{ Start, End int }

// Match is one accepted, non-overlapping match. Start and End are byte
// offsets into the text passed to Match; Entry points into the automaton
// (read-only, valid as long as the automaton).
type Match struct {
	Start, End int
	Entry      *Entry
}

// Options narrows one Match call.
type Options struct {
	Blocked  []Span                 // byte ranges (protected tokens) no match may touch
	Excluded map[uuid.UUID]struct{} // entries skipped, for retry
}

// Errors returned by Build and the regex validation.
var (
	ErrRegexInvalid  = errors.New("glossary: invalid regex")
	ErrInvalidEntry  = errors.New("glossary: invalid entry")
	ErrTooManyEntry  = errors.New("glossary: too many entries")
	ErrTooManyRegexp = errors.New("glossary: too many regex entries")
	// ErrTooManyCandidates is returned by Match when the text produces more
	// distinct candidate spans than the cap; no partial result is returned.
	ErrTooManyCandidates = errors.New("glossary: too many match candidates")
)
