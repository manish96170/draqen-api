package customers

import "github.com/manish96170/draqen-api/internal/platform/apperr"

// Problem codes of notes and project links.
const (
	CodeLinkLimit       = "project_link_limit"
	CodePinnedLimit     = "pinned_limit"
	CodeMentionNotStaff = "mention_not_internal"
	CodeProjectLinked   = "project_already_linked"
	KeyLinkLimit        = "customers.error.project_link_limit"
	KeyPinnedLimit      = "customers.error.pinned_limit"
	KeyMentionNotStaff  = "customers.error.mention_not_internal"
	KeyProjectLinked    = "customers.error.project_already_linked"
	KeyNoteNotFound     = "customers.error.note_not_found"
	KeyProjectNotFound  = "customers.error.project_not_found"
)

// NoteNotFound is the 404 of a note that is absent or deleted.
func NoteNotFound() *apperr.Error {
	e := apperr.NotFound("note")
	e.MessageKey = KeyNoteNotFound
	return e
}

// ProjectNotFound is the 404 of a project that is absent, deleted or not readable by the actor: the same error for all three.
func ProjectNotFound() *apperr.Error {
	e := apperr.NotFound("project")
	e.MessageKey = KeyProjectNotFound
	return e
}

// PinnedLimit is the 422 of a sixth pinned note (RULE-71).
func PinnedLimit() *apperr.Error {
	e := unprocessable("is_pinned", CodePinnedLimit, KeyPinnedLimit, "At most 5 pinned notes.")
	return e
}

// MentionNotStaff is the 422 of a mention of a user who is not an active internal member (RULE-71).
func MentionNotStaff() *apperr.Error {
	return unprocessable("body", CodeMentionNotStaff, KeyMentionNotStaff, "Notes can mention internal members only.")
}

// ProjectAlreadyLinked is the 409 of a link that exists.
func ProjectAlreadyLinked() *apperr.Error { return conflictCode(CodeProjectLinked, KeyProjectLinked) }

// LinkLimit is the 422 of a customer that already has the most linked projects.
func LinkLimit() *apperr.Error {
	return unprocessable("project_id", CodeLinkLimit, KeyLinkLimit, "At most 500 linked projects.")
}
