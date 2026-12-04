package richtext

import "github.com/google/uuid"

// Derived is the result of Normalize.
type Derived struct {
	Canonical                                            Doc
	Text                                                 string
	Preview                                              string
	MentionUserIDs, IssueLinkIDs, FileIDs, AnchorMarkIDs []uuid.UUID
}
