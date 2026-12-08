// Package segment cuts the translatable text out of a rich text document, protects what a provider must not touch, and
// puts the translation back (F24 8.3, 8.4).
//
// Known deviations and duties (all open owner questions, see the PR of F24-04):
//   - RULE-16: image.alt, link.title and a table caption are NOT translated; the F05 v1 schema has no translatable
//     flags and no caption node, so the attributes are kept verbatim. image.alt is the likely first flag.
//   - The spec says issueRef; the F05 schema node is issueLink and the code follows the schema (any inline node it
//     does not know is an atom, so both are protected).
//   - Rebuild is all-or-nothing: one invalid text fails the whole document. A caller that wants partial failure
//     (segment_failed) calls Extraction.ValidateBlock per block and passes Block.Source for the failed ones.
//   - Validate checks tokens only. A text that is empty or white space passes when the block has no token to lose;
//     a caller that must not accept it calls RequireText.
//   - A URL ends at white space and at < > " { } | \ ^ ` (and CJK sentence marks): the text after a "|" is translated.
//     A URL longer than MaxURLBytes fails with CodeURLTooLong.
package segment

import "errors"

// Limits of one extraction (proposals awaiting owner, like the scan limits of F24-01). The node limit mirrors the
// richtext limit; the doc is untrusted until normalised, so the walk bounds itself.
const (
	MaxDocBytes = 2 << 20
	MaxNodes    = 20000
	MaxDepth    = 32
)

// Codes of Error. They are stable identifiers for logs and for the retry driver (F24-03).
const (
	CodeBadDoc         = "segment_bad_doc"
	CodeTooLarge       = "segment_too_large"
	CodeTooDeep        = "segment_too_deep"
	CodeCollision      = "segment_token_collision"
	CodeCount          = "segment_count_mismatch"
	CodeMissing        = "placeholder_missing"
	CodeDuplicated     = "placeholder_duplicated"
	CodeUnknown        = "placeholder_unknown"
	CodeMalformed      = "placeholder_malformed"
	CodeOrder          = "placeholder_order"
	CodeScanLimit      = "placeholder_scan_limit"
	CodeURLTooLong     = "segment_url_too_long"
	CodeEmpty          = "segment_empty_translation"
	maxProblemsPerText = 100
)

// Error is the failure of Extract, Rebuild or Validate. ID names the placeholder ("p3", "r2") when there is one.
type Error struct {
	Code string
	ID   string
}

func (e *Error) Error() string {
	if e.ID == "" {
		return "segment: " + e.Code
	}
	return "segment: " + e.Code + " " + e.ID
}

// ErrNilExtraction is returned by Rebuild for an Extraction that did not come from Extract.
var ErrNilExtraction = errors.New("segment: nil extraction")

// Options configures extraction. TeamKeys holds the upper-case issue-key prefixes known at request time (F24 RULE-16);
// a nil set protects no issue key, an unknown prefix is translated as normal text.
type Options struct {
	Mode     Mode
	TeamKeys map[string]struct{}
}

// Held is what a p token stands for: a whole original node (Node) or a literal piece of text (Text, with the marks it
// had; a literal rebuilt outside any run keeps them).
type Held struct {
	Node  map[string]any
	Text  string
	Marks []any
}

// Run is what an r token stands for: the marks (attrs verbatim, e.g. a link href) of a stretch of text.
type Run struct{ Marks []any }

// Block is one textblock as a provider-safe string. Source holds only translatable text and tokens; ids are unique in
// the block (one counter for p and r, NextID is the next free one, for the glossary tokens). Translatable is false when
// no letter or digit is left outside the tokens (nothing to send).
type Block struct {
	Path         []int
	Source       string
	Atoms        map[int]Held
	Runs         map[int]Run
	NextID       int
	Translatable bool
}

// Extraction is the result of Extract: the blocks in document order and the document they were cut from.
type Extraction struct {
	Blocks []Block
	Mode   Mode
	doc    any
}
