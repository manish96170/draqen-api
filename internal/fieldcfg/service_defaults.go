package fieldcfg

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Defaults returns the create defaults of the folded configuration (F06 4.3): static values as stored, current_user as the caller id for user
// fields, team_default and role_default from Seeds (nil Seeds omits them; role defaults are F06-15). Hidden and archived fields get none.
func (s *Service) Defaults(ctx context.Context, q db.Querier, in DefaultsInput) (map[string]json.RawMessage, error) {
	e, err := s.Effective(ctx, q, in.Workspace, in.TeamID, in.IssueTypeID)
	if err != nil {
		return nil, err
	}
	return s.DefaultsFor(ctx, q, in, e)
}

// DefaultsFor is Defaults over an already folded (for example cached) configuration; it reads nothing but the seed source.
func (s *Service) DefaultsFor(ctx context.Context, q db.Querier, in DefaultsInput, e *Effective) (map[string]json.RawMessage, error) {
	out := map[string]json.RawMessage{}
	for i := range e.Items {
		r := &e.Items[i]
		if r.Archived || !r.IsVisible {
			continue
		}
		raw, ok, err := s.defaultOf(ctx, q, in, r)
		if err != nil {
			return nil, err
		}
		if ok {
			out[r.Field] = raw
		}
	}
	return out, nil
}

func (s *Service) defaultOf(ctx context.Context, q db.Querier, in DefaultsInput, r *Resolved) (json.RawMessage, bool, error) {
	switch r.DefaultKind {
	case DefaultStatic:
		return r.DefaultValue, len(r.DefaultValue) > 0, nil
	case DefaultCurrentUser:
		if !strings.HasPrefix(r.Type, "user") || in.UserID == uuid.Nil {
			return nil, false, nil
		}
		raw, err := json.Marshal(in.UserID)
		return raw, err == nil, err
	case DefaultTeamDefault, DefaultRoleDefault:
		if s.Seeds == nil {
			return nil, false, nil
		}
		return s.Seeds.Value(ctx, q, in, r.Field, r.DefaultKind)
	}
	return nil, false, nil
}
