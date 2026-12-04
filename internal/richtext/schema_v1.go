package richtext

import "encoding/json"

// Doc is the stored envelope of a rich text field.
type Doc struct {
	Schema int             `json:"schema"`
	Doc    json.RawMessage `json:"doc"`
}

// Profile selects the rules of one editor surface.
type Profile int

// Profiles of F05 section 8.1.
const (
	ProfileIssueField Profile = iota + 1
	ProfileComment
	ProfileDocument
)

// Options configures Normalize.
type Options struct {
	Profile    Profile
	Visibility string
	MaxBytes   int
}
