package cycles

import (
	"errors"

	"github.com/google/uuid"
)

var (
	// ErrNotFound: no such cycle in the workspace of the transaction (also another workspace's id, RULE-38).
	ErrNotFound = errors.New("cycles: cycle not found")
	// ErrVersionConflict: expected version differs from the stored version.
	ErrVersionConflict = errors.New("cycles: version conflict")
	// ErrOverlap: the cycle plus cooldown overlaps another cycle of the team (SQLSTATE 23P01, RULE-3).
	ErrOverlap = errors.New("cycles: cycle_overlap")
	// ErrNumberTaken: (team_id, number) exists (SQLSTATE 23505); the caller retries once under the team lock (RULE-3).
	ErrNumberTaken = errors.New("cycles: number taken")
	// ErrBadCursor: the page cursor is not one this repo issued.
	ErrBadCursor = errors.New("cycles: invalid cursor")
	// ErrNoCursorKey: the store has no (or a too short) cursor signing key.
	ErrNoCursorKey = errors.New("cycles: cursor key not configured")
	// ErrBadQuery: the list query is invalid (page size, state, order).
	ErrBadQuery = errors.New("cycles: invalid list query")
	// ErrPageTooLarge: first is above the page cap of the workspace.
	ErrPageTooLarge = errors.New("cycles: first is above the page cap")
	// ErrBadDeps: New was called without a required collaborator.
	ErrBadDeps = errors.New("cycles: missing dependency")
	// ErrPolicyUnavailable: the team settings cannot be read (a key missing from the settings registry, or an unusable value); the generic 503 service_unavailable (no feature code).
	ErrPolicyUnavailable = errors.New("cycles: policy unavailable")
	// ErrNoActor: the context carries no actor, so nothing can be authorized.
	ErrNoActor = errors.New("cycles: no actor in context")
)

var (
	// ErrDisabled: cycles.enabled is false for the team (RULE-1, cycles_disabled).
	ErrDisabled = errors.New("cycles: cycles_disabled")
	// ErrStarted: the cycle starts at or before now and cannot be deleted (RULE-5, cycle_started).
	ErrStarted = errors.New("cycles: cycle_started")
	// ErrHasIssues: the cycle holds issues and cannot be deleted (RULE-5, cycle_has_issues).
	ErrHasIssues = errors.New("cycles: cycle_has_issues")
	// ErrTeamTarget: the team does not exist or is hidden from the caller (hidden equals absent, ADR-008).
	ErrTeamTarget = errors.New("cycles: team not found")
)

// OverlapError wraps ErrOverlap with the cycle that is in the way (extensions.conflicting_cycle_id, RULE-3); ConflictingID is Nil when only the
// constraint named the conflict.
type OverlapError struct{ ConflictingID uuid.UUID }

func (e *OverlapError) Error() string { return ErrOverlap.Error() }
func (e *OverlapError) Unwrap() error { return ErrOverlap }

// ConflictError wraps ErrVersionConflict with the row as it is stored now.
type ConflictError struct{ Current Cycle }

func (e *ConflictError) Error() string { return ErrVersionConflict.Error() }
func (e *ConflictError) Unwrap() error { return ErrVersionConflict }

// FieldError is an input problem of one field; the handler renders it as validation_failed.
type FieldError struct{ Path, Code, Message string }

func (e *FieldError) Error() string { return "cycles: " + e.Path + ": " + e.Code }

var (
	// ErrCompleted: the cycle is already completed, or a completion job of it is running (RULE-9: 409 conflict, also for a double click).
	ErrCompleted = errors.New("cycles: cycle already completed")
	// ErrNotStarted: an upcoming cycle cannot be completed (409 conflict).
	ErrNotStarted = errors.New("cycles: cycle not started")
	// ErrNoMover: the completion collaborators (issue mover, completion store, job enqueuer) are not wired; completion fails closed (503).
	ErrNoMover = errors.New("cycles: completion is not wired")
)

var (
	// ErrCapacityDisabled: cycles.capacity_enabled is false for the team; a put answers 409 capacity_disabled (RULE-17).
	ErrCapacityDisabled = errors.New("cycles: capacity_disabled")
	// ErrNoCapacity: the capacity collaborators are not wired; the capacity operations fail closed (503).
	ErrNoCapacity = errors.New("cycles: capacity is not wired")
)
