package cycles

import "errors"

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
)
