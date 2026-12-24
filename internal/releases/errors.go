package releases

import "errors"

var (
	// ErrNotFound: no such version in the workspace of the transaction (also another workspace's id, RULE-38).
	ErrNotFound = errors.New("releases: version not found")
	// ErrVersionConflict: expected_version differs from the stored version; a *ConflictError carries the current row.
	ErrVersionConflict = errors.New("releases: version conflict")
	// ErrNameTaken: the name exists among the non-deleted versions of the scope, case-insensitively (RULE-22, version_name_taken).
	ErrNameTaken = errors.New("releases: version_name_taken")
	// ErrScopeMismatch: the issue is outside the scope of the version (RULE-23, version_scope_mismatch).
	ErrScopeMismatch = errors.New("releases: version_scope_mismatch")
	// ErrInvalidTransition: the state change is not an edge of the RULE-24 machine (invalid_state_transition).
	ErrInvalidTransition = errors.New("releases: invalid_state_transition")
	// ErrReleasePublished: the version has a published release and cannot be deleted (RULE-27, release_published).
	ErrReleasePublished = errors.New("releases: release_published")
	// ErrSyncedReadonly: the state of a synced version follows its source (RULE-37, synced_readonly).
	ErrSyncedReadonly = errors.New("releases: synced_readonly")
	// ErrScopeTarget: the team or project named by the scope does not exist in the workspace.
	ErrScopeTarget = errors.New("releases: scope target not found")
	// ErrNoCursorKey: the store has no (or a too short) cursor signing key.
	ErrNoCursorKey = errors.New("releases: cursor key not configured")
	// ErrBadCursor: the page cursor is not one this store issued.
	ErrBadCursor = errors.New("releases: invalid cursor")
	// ErrBadQuery: the list query is invalid (page size, state, kind).
	ErrBadQuery = errors.New("releases: invalid list query")
	// ErrPageTooLarge: first is above the page cap of the workspace.
	ErrPageTooLarge = errors.New("releases: first is above the page cap")
)

// ConflictError wraps ErrVersionConflict with the row as it is stored now.
type ConflictError struct{ Current Version }

func (e *ConflictError) Error() string { return ErrVersionConflict.Error() }
func (e *ConflictError) Unwrap() error { return ErrVersionConflict }

// FieldError is an input problem of one field (RULE-22 scope and name checks); the handler renders it as validation_failed.
type FieldError struct{ Path, Code, Message string }

func (e *FieldError) Error() string { return "releases: " + e.Path + ": " + e.Code }
