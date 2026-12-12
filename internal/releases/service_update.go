package releases

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// buildChange validates a patch against the locked row and returns the column changes plus the names of the changed metadata fields. The
// state machine is RULE-24; move_unresolved_to belongs to F11-13 and is refused until that unit lands.
func (s *Versions) buildChange(ctx context.Context, tx db.Tx, cur Version, in UpdateInput) (Change, StateChange, []string, error) {
	var c Change
	var sc StateChange
	var changed []string
	if in.MoveUnresolvedTo.Set && in.MoveUnresolvedTo.Val != nil {
		return c, sc, nil, bad("move_unresolved_to", "not_supported", "Moving unresolved issues is not available on this endpoint yet.")
	}
	if in.Name != nil {
		n, fe := CleanName(*in.Name)
		if fe != nil {
			return c, sc, nil, fe
		}
		c.Name, changed = &n, append(changed, "name")
	}
	if in.Description.Set {
		if fe := checkDescription(in.Description.Val); fe != nil {
			return c, sc, nil, fe
		}
		c.Description, changed = in.Description, append(changed, "description")
	}
	var fe *FieldError
	if c.StartDate, fe = optDate("start_date", in.StartDate); fe != nil {
		return c, sc, nil, fe
	}
	if c.ReleaseDate, fe = optDate("release_date", in.ReleaseDate); fe != nil {
		return c, sc, nil, fe
	}
	if in.StartDate.Set {
		changed = append(changed, "start_date")
	}
	if in.ReleaseDate.Set {
		changed = append(changed, "release_date")
	}
	if in.SortBefore.Set {
		key, err := s.Store.SortKeyBefore(ctx, tx, cur.WorkspaceID, in.SortBefore.Val)
		if err != nil {
			return c, sc, nil, err
		}
		c.SortKey, changed = &key, append(changed, "sort_key")
	}
	if in.State != nil && *in.State != cur.State {
		var err error
		if sc, err = ApplyTransition(clock.From(ctx).Now(), cur, *in.State); err != nil {
			return c, sc, nil, err
		}
		c.State, c.ReleasedAt, c.ArchivedAt = &sc.To, sc.ReleasedAt, sc.ArchivedAt
	} else if in.State != nil && !in.State.Valid() {
		return c, sc, nil, ErrInvalidTransition
	}
	return c, sc, changed, nil
}

// Update locks the version, applies a patch and stages the release.* events (RULE-24). expected_version, when given, must equal the stored
// version (ErrVersionConflict carrying the stored row otherwise). A patch that changes nothing returns the row and stages nothing.
func (s *Versions) Update(ctx context.Context, tx db.Tx, id uuid.UUID, in UpdateInput) (Result, error) {
	a := actorOf(ctx)
	cur, err := s.Store.Lock(ctx, tx, a.WorkspaceID, id)
	if err != nil {
		return Result{}, err
	}
	if err := s.visible(ctx, tx, cur); err != nil {
		return Result{}, err
	}
	if in.Expected != nil && *in.Expected != cur.Version {
		return Result{}, &ConflictError{Current: cur}
	}
	c, sc, changed, err := s.buildChange(ctx, tx, cur, in)
	if err != nil {
		return Result{}, err
	}
	if c.State == nil && len(changed) == 0 {
		return Result{Version: cur}, nil
	}
	next, err := s.Store.Update(ctx, tx, a.WorkspaceID, id, cur.Version, c)
	if err != nil {
		return Result{}, err
	}
	return Result{Version: next}, s.stage(ctx, tx, next, evUpdated(cur, next, changed, sc.Released, clock.From(ctx).Now()))
}

// Delete soft-deletes a version and drops its links (RULE-27); a published release blocks it.
func (s *Versions) Delete(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	a := actorOf(ctx)
	cur, err := s.Store.Lock(ctx, tx, a.WorkspaceID, id)
	if err != nil {
		return err
	}
	if err := s.visible(ctx, tx, cur); err != nil {
		return err
	}
	if err := s.Store.SoftDelete(ctx, tx, a.WorkspaceID, id); err != nil {
		return err
	}
	cur.Version++
	return s.stage(ctx, tx, cur, evDeleted(cur))
}
