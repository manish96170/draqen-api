package translation

import "github.com/google/uuid"

// Target types of translation.completed.
const (
	TargetReplyPreview = "reply_preview"
	TargetKBArticle    = "kb_article"
	TargetDocument     = "document"
)

// TargetInput translates stored content through the loader of Kind. ExpectedVersion 0 skips the RULE-26 check.
type TargetInput struct {
	Kind            string
	ID              uuid.UUID
	Field           string
	SourceLang      string
	TargetLang      string
	ExpectedVersion int
	RequestID       string
}

// DocInput translates an in-memory doc or text (reply preview, tester, KB drafts). Doc is the JSON of the doc node; when empty, Text is
// used. TargetType defaults to reply_preview; TargetID defaults to RequestID.
type DocInput struct {
	Doc        []byte
	Text       string
	SourceLang string
	TargetLang string
	TeamID     *uuid.UUID
	CustomerID *uuid.UUID
	TargetType string
	TargetID   string
	RequestID  string
}

// TestInput is the glossary tester (RULE-38): at most MaxTestChars; SkipProvider performs protect and restore only.
type TestInput struct {
	Text         string
	SourceLang   string
	TargetLang   string
	TeamID       *uuid.UUID
	CustomerID   *uuid.UUID
	SkipProvider bool
	RequestID    string
}

// MaxTestChars is the tester limit of RULE-38.
const MaxTestChars = 2000

// AppliedTerm is one glossary term of the report, aggregated by entry and status.
type AppliedTerm struct {
	EntryID     uuid.UUID
	GlossaryID  uuid.UUID
	Scope       string
	Term        string
	Action      string // keep or replace
	Replacement string
	Count       int
	Status      string
}

// SegStats counts segments (blocks): total, served from the cache, failed.
type SegStats struct{ Total, Cached, Failed int }

// Result is a translation. Doc is the translated doc JSON (nil for plain text input). Text is the plain result or, for a doc, empty.
type Result struct {
	Doc             []byte
	Text            string
	SourceLang      string
	TargetLang      string
	Provider        string
	CacheHit        bool
	GlossaryApplied bool
	AppliedTerms    []AppliedTerm
	BilledChars     int64
	Segments        SegStats
}

// TestResult is the outcome of TestText.
type TestResult struct {
	Result
	Skipped bool
}

// Detection is a local language detection: Lang is "" when the text is too short or the confidence is below the threshold.
type Detection struct {
	Lang       string
	Confidence float64
}
