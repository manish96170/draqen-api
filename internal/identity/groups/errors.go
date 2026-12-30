package groups

import (
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

var (
	// ErrEscalationForbidden: adding the user would give a role the actor could not grant itself (RULE-14, code escalation_forbidden, 403).
	ErrEscalationForbidden = apperr.New(apperr.CodeEscalationForbidden, "")
	// ErrNotFound: no such group in the workspace of the transaction (another tenant's group is the same as an absent one).
	ErrNotFound = errors.New("groups: group not found")
	// ErrNoActor: the context has no actor of the workspace, nothing can be authorized (fail closed).
	ErrNoActor = errors.New("groups: no actor in context")
	// ErrTenantMismatch: the transaction, the actor and the requested workspace are not the same tenant (fail closed).
	ErrTenantMismatch = errors.New("groups: transaction is not the tenant of the request")
	// ErrBadDeps: New was called without a required collaborator.
	ErrBadDeps = errors.New("groups: missing dependency")
	// ErrVersionConflict: the expected version differs from the stored one.
	ErrVersionConflict = errors.New("groups: version conflict")
	// ErrNameTaken: another live group of the workspace has the name (case-insensitive).
	ErrNameTaken = errors.New("groups: name_taken")
	// ErrArchived: the group is archived; it takes no edits and no members.
	ErrArchived = errors.New("groups: group_archived")
	// ErrSourceReadonly: membership of a scim, oidc or saml group is read-only (RULE-16).
	ErrSourceReadonly = errors.New("err.group_source_readonly")
	// ErrMemberTypeMismatch: a user does not have the member type of the group (RULE-16, homogeneous groups).
	ErrMemberTypeMismatch = errors.New("groups: member_type_mismatch")
	// ErrOrganizationMismatch: a user of another organisation joins an organisation-owned group (trigger rule of data-model 3.19).
	ErrOrganizationMismatch = errors.New("groups: organization_mismatch")
	// ErrMemberNotFound: a user is not an active member of this workspace (an unknown, removed or foreign user look the same).
	ErrMemberNotFound = errors.New("groups: user is not a member of the workspace")
	// ErrNotAMember: the user is not in the group.
	ErrNotAMember = errors.New("groups: user is not a member of the group")
)

// ConflictError wraps ErrVersionConflict with the group as stored now (409 conflict with the current object, RULE-64).
type ConflictError struct{ Current Group }

func (e *ConflictError) Error() string { return ErrVersionConflict.Error() }
func (e *ConflictError) Unwrap() error { return ErrVersionConflict }

// FieldError is an input problem of one field; the handler renders validation_failed.
type FieldError struct{ Path, Code, Message string }

func (e *FieldError) Error() string { return "groups: " + e.Path + ": " + e.Code }
