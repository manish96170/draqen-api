package richtext

import "encoding/json"

// Public interface of this module, declared by feature F05 and extended by F13 (KB-03). The helpers below are pure: no
// database, no clock, no goroutines. Every function validates its Doc with Normalize first.

// HTMLProfile selects the audience of ToHTML (F13 RULE-39). The zero value is not a profile.
type HTMLProfile int

// Audiences of ToHTML.
const (
	HTMLKBPublic HTMLProfile = iota + 1
	HTMLKBCustomer
	HTMLKBInternal
)

// HTMLOptions configures ToHTML. Every callback answer is untrusted: it is escaped and URLs are re-checked against the
// profile's scheme allow-list. A nil callback means "unknown". Heading ids are written unless NoHeadingIDs is set.
type HTMLOptions struct {
	Profile      HTMLProfile
	FileURL      func(fileID string) (string, bool)  // false or nil: the image is dropped, its alt text stays
	UserLabel    func(userID string) (string, bool)  // kb_internal only
	IssueKey     func(issueID string) (string, bool) // kb_internal only
	LinkRewrite  func(href string) (string, bool)    // optional; false drops the anchor, the result is re-checked
	NoHeadingIDs bool
}

// Anchor is one heading of a document, in document order. ID is unique per document and shared by ToHTML and KB-15.
type Anchor struct {
	Index int
	Level int
	ID    string
	Text  string
}

// ExcerptOptions configures Excerpt. MaxBlocks 0 means 3 (clamped to 1..50); MaxChars 0 means 300 and a negative value
// switches the limit off; HeadingAnchor starts the excerpt at that top-level heading; StripPrivate removes mentions and
// issue links.
type ExcerptOptions struct {
	MaxBlocks     int
	MaxChars      int
	HeadingAnchor string
	StripPrivate  bool
}

// BlockOp is one row of a block diff. Op is equal, insert, delete or replace (names as in the F12 VersionDiff); an index
// is -1 when the block does not exist on that side.
type BlockOp struct {
	Op     string          `json:"op"`
	AIndex int             `json:"a_index"`
	BIndex int             `json:"b_index"`
	NodeA  json.RawMessage `json:"node_a,omitempty"`
	NodeB  json.RawMessage `json:"node_b,omitempty"`
}

// DiffStats counts the rows of a BlockDiff that are not equal.
type DiffStats struct {
	Added   int `json:"added"`
	Removed int `json:"removed"`
	Changed int `json:"changed"`
}

// BlockDiff is the top-level block diff of two documents.
type BlockDiff struct {
	Blocks []BlockOp `json:"blocks"`
	Stats  DiffStats `json:"stats"`
}
