package teams

import "errors"

var (
	// ErrNotFound: no such team in the workspace of the transaction, or it is hidden from the caller (hidden equals absent).
	ErrNotFound = errors.New("teams: team not found")
	// ErrParentNotFound: the parent team does not exist or is hidden from the caller.
	ErrParentNotFound = errors.New("teams: parent team not found")
	// ErrNoActor: the context has no actor of the workspace, nothing can be authorized (fail closed).
	ErrNoActor = errors.New("teams: no actor in context")
	// ErrTenantMismatch: the transaction, the actor and the requested workspace are not the same tenant (fail closed).
	ErrTenantMismatch = errors.New("teams: transaction is not the tenant of the request")
	// ErrBadKey: the key does not match ^[A-Z][A-Z0-9]{1,9}$ after upper-casing.
	ErrBadKey = errors.New("teams: key_invalid")
	// ErrKeyReserved: the key is on the reserved word list (key_reserved).
	ErrKeyReserved = errors.New("teams: key_reserved")
	// ErrAliasLimit: the team already keeps MaxAliases retired keys (alias_limit).
	ErrAliasLimit = errors.New("teams: alias_limit")
	// ErrVersionConflict: the expected version differs from the stored one.
	ErrVersionConflict = errors.New("teams: version conflict")
	// ErrInvalidTree: private parent, depth, cycle or organisation rule of the tree was refused.
	ErrInvalidTree = errors.New("teams: invalid team tree")
	// ErrBadDeps: New was called without a required collaborator.
	ErrBadDeps = errors.New("teams: missing dependency")
	// ErrKeyTaken: the key is the key or an alias of a team, or reserved. Retaking an own retired key and a reserved key of a purged team stay refused (QB-4).
	// The error is the same for a team, an alias and a row the caller cannot see, so a hidden collision is not disclosed.
	ErrKeyTaken = errors.New("teams: key_taken")
	// ErrNoAuthority: LockKey was called without the issue-create authority it requires of its trusted caller (fail closed).
	ErrNoAuthority = errors.New("teams: caller lacks issue-create authority on the team")
	// ErrKeyChangeRequiresConfirmation: the key is locked and confirm_key_change was not set.
	ErrKeyChangeRequiresConfirmation = errors.New("teams: key_change_requires_confirmation")
)

// ConfirmationError wraps ErrKeyChangeRequiresConfirmation with the impact.
type ConfirmationError struct{ Impact KeyImpact }

func (e *ConfirmationError) Error() string { return ErrKeyChangeRequiresConfirmation.Error() }
func (e *ConfirmationError) Unwrap() error { return ErrKeyChangeRequiresConfirmation }

// ConflictError wraps ErrVersionConflict with the team as stored now.
type ConflictError struct{ Current Team }

func (e *ConflictError) Error() string { return ErrVersionConflict.Error() }
func (e *ConflictError) Unwrap() error { return ErrVersionConflict }

// FieldError is an input problem of one field; the handler renders validation_failed.
type FieldError struct{ Path, Code, Message string }

func (e *FieldError) Error() string { return "teams: " + e.Path + ": " + e.Code }
