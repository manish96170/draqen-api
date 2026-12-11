package issueviews

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var (
	// ErrViewNotFound: the saved view does not exist, is deleted, or is not visible to the user (RLS and the personal-view rule).
	ErrViewNotFound = errors.New("issueviews: saved view not found")
	// ErrVersionConflict: expected_version differs from the stored version; the *ConflictError carries the current state.
	ErrVersionConflict = errors.New("issueviews: display override version conflict")
)

// Key addresses one own override row. Every store call needs all three parts.
type Key struct{ Workspace, User, View uuid.UUID }

// State is the ViewUserState of the contract. Version 0 means no override is stored (display is then empty).
type State struct {
	SavedViewID     uuid.UUID       `json:"saved_view_id"`
	Display         json.RawMessage `json:"display"`
	CollapsedGroups []string        `json:"collapsed_groups"`
	Version         int             `json:"version"`
}

// ConflictError wraps ErrVersionConflict with the row as it is stored now.
type ConflictError struct{ Current State }

func (e *ConflictError) Error() string { return ErrVersionConflict.Error() }
func (e *ConflictError) Unwrap() error { return ErrVersionConflict }

// PutInput is a validated replacement. Expected nil replaces without a check; 0 requires that no row exists; n requires version n.
type PutInput struct {
	Display         Display
	CollapsedGroups []string
	Expected        *int
}

// DisplayStore reads and writes the own override rows inside a tenant transaction the caller opened (db.WithTx with the actor in ctx).
type DisplayStore interface {
	// ViewTeam checks the view is visible to the user and returns its team id (uuid.Nil for workspace views).
	ViewTeam(ctx context.Context, q db.Querier, k Key) (uuid.UUID, error)
	Read(ctx context.Context, q db.Querier, k Key) (State, error)
	// Replace and Reset revalidate inside the write transaction: they lock the view row (FOR SHARE) and return ErrViewNotFound, writing
	// nothing, when the view is no longer visible to the user or its team differs from team, the one the caller authorized.
	Replace(ctx context.Context, q db.Querier, k Key, team uuid.UUID, in PutInput) (State, error)
	Reset(ctx context.Context, q db.Querier, k Key, team uuid.UUID) error
}

// PgDisplayStore implements DisplayStore over saved_view_user_state.
type PgDisplayStore struct{}

var _ DisplayStore = PgDisplayStore{}

func emptyState(k Key) State {
	return State{SavedViewID: k.View, Display: json.RawMessage("{}"), CollapsedGroups: []string{}}
}

func (PgDisplayStore) ViewTeam(ctx context.Context, q db.Querier, k Key) (uuid.UUID, error) {
	return viewTeam(ctx, q, sqlViewRef, k)
}

func viewTeam(ctx context.Context, q db.Querier, sql string, k Key) (uuid.UUID, error) {
	var team *uuid.UUID
	err := q.QueryRow(ctx, sql, k.Workspace, k.View, k.User).Scan(&team)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, ErrViewNotFound
	case err != nil:
		return uuid.Nil, err
	case team == nil:
		return uuid.Nil, nil
	}
	return *team, nil
}

// lockView re-checks, in the caller's write transaction, that the view is visible to the user and still in the authorized team, and
// holds a share lock on it so a soft delete or a team change waits for this transaction.
func lockView(ctx context.Context, q db.Querier, k Key, team uuid.UUID) error {
	got, err := viewTeam(ctx, q, sqlViewLock, k)
	if err != nil {
		return err
	}
	if got != team {
		return ErrViewNotFound
	}
	return nil
}

func scanState(row pgx.Row) (State, error) {
	var s State
	var groups []byte
	if err := row.Scan(&s.SavedViewID, &s.Display, &groups, &s.Version); err != nil {
		return State{}, err
	}
	if err := json.Unmarshal(groups, &s.CollapsedGroups); err != nil {
		return State{}, err
	}
	if s.CollapsedGroups == nil {
		s.CollapsedGroups = []string{}
	}
	return s, nil
}

func (PgDisplayStore) Read(ctx context.Context, q db.Querier, k Key) (State, error) {
	s, err := scanState(q.QueryRow(ctx, sqlStateGet, k.Workspace, k.View, k.User))
	if errors.Is(err, pgx.ErrNoRows) {
		return emptyState(k), nil
	}
	return s, err
}

func (p PgDisplayStore) Replace(ctx context.Context, q db.Querier, k Key, team uuid.UUID, in PutInput) (State, error) {
	if err := lockView(ctx, q, k, team); err != nil {
		return State{}, err
	}
	disp, err := json.Marshal(in.Display)
	if err != nil {
		return State{}, err
	}
	groups := in.CollapsedGroups
	if groups == nil {
		groups = []string{}
	}
	gb, err := json.Marshal(groups)
	if err != nil {
		return State{}, err
	}
	var row pgx.Row
	switch {
	case in.Expected == nil:
		row = q.QueryRow(ctx, sqlStateReplace, k.Workspace, k.View, k.User, disp, gb)
	case *in.Expected == 0:
		row = q.QueryRow(ctx, sqlStateCreate, k.Workspace, k.View, k.User, disp, gb)
	default:
		row = q.QueryRow(ctx, sqlStateUpdate, k.Workspace, k.View, k.User, disp, gb, *in.Expected)
	}
	s, err := scanState(row)
	if errors.Is(err, pgx.ErrNoRows) {
		cur, gerr := p.Read(ctx, q, k)
		if gerr != nil {
			return State{}, gerr
		}
		return State{}, &ConflictError{Current: cur}
	}
	return s, err
}

func (PgDisplayStore) Reset(ctx context.Context, q db.Querier, k Key, team uuid.UUID) error {
	if err := lockView(ctx, q, k, team); err != nil {
		return err
	}
	_, err := q.Exec(ctx, sqlStateDelete, k.Workspace, k.View, k.User)
	return err
}
