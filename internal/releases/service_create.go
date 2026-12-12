package releases

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// prepare validates a create request (RULE-22) and builds the insert input except the id and the sort key.
func prepare(in CreateInput) (NewVersion, error) {
	if fe := ValidateScope(in.ScopeType, in.TeamID, in.ProjectID); fe != nil {
		return NewVersion{}, fe
	}
	name, fe := CleanName(in.Name)
	if fe != nil {
		return NewVersion{}, fe
	}
	if fe := checkDescription(in.Description); fe != nil {
		return NewVersion{}, fe
	}
	nv := NewVersion{ScopeType: in.ScopeType, TeamID: in.TeamID, ProjectID: in.ProjectID, Name: name, Description: in.Description}
	var err *FieldError
	if in.StartDate != nil {
		if nv.StartDate, err = parseDate("start_date", *in.StartDate); err != nil {
			return NewVersion{}, err
		}
	}
	if in.ReleaseDate != nil {
		if nv.ReleaseDate, err = parseDate("release_date", *in.ReleaseDate); err != nil {
			return NewVersion{}, err
		}
	}
	return nv, nil
}

// Create inserts a planned version and stages release.created. The unique name index answers RULE-22 (ErrNameTaken); a team the caller cannot
// see, or one that does not exist, is ErrScopeTarget.
func (s *Versions) Create(ctx context.Context, tx db.Tx, in CreateInput) (Result, error) {
	nv, err := prepare(in)
	if err != nil {
		return Result{}, err
	}
	a := actorOf(ctx)
	nv.ID, nv.WorkspaceID = newID(), a.WorkspaceID
	if a.UserID != uuid.Nil {
		nv.CreatedByID = &a.UserID
	}
	if nv.TeamID != nil && a.UserID != uuid.Nil {
		if ok, err := s.Store.TeamVisible(ctx, tx, a.WorkspaceID, a.UserID, *nv.TeamID); err != nil || !ok {
			return Result{}, orScopeTarget(err)
		}
	}
	if nv.SortKey, err = s.Store.SortKeyBefore(ctx, tx, a.WorkspaceID, nil); err != nil {
		return Result{}, err
	}
	v, err := s.Store.Insert(ctx, tx, nv)
	if err != nil {
		return Result{}, err
	}
	return Result{Version: v}, s.stage(ctx, tx, v, evCreated(v))
}

func orScopeTarget(err error) error {
	if err != nil {
		return err
	}
	return ErrScopeTarget
}
