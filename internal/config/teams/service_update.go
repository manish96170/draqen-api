package teams

import (
	"context"
	"github.com/google/uuid"
	"reflect"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Update patches a team under its row lock and stages team.updated (and team.key_changed). A team the actor cannot see answers ErrNotFound before any
// permission check, so a hidden team is never told apart from an absent one. A key change locks the row FOR UPDATE and needs team.key.change; once the
// key is locked (the first issue exists) it also needs ConfirmKeyChange (RULE-7). Reparent, privacy and archive belong to F03-10.
func (s *Service) Update(ctx context.Context, tx db.Tx, id uuid.UUID, in UpdateInput) (Team, error) {
	a, err := tenant(ctx, tx, true)
	if err != nil {
		return Team{}, err
	}
	mode := LockNoKey
	if in.Key != nil {
		mode = LockUpdate
	}
	cur, err := s.store.Get(ctx, tx, a.WorkspaceID, id, mode)
	if err != nil {
		return Team{}, err
	}
	if ok, err := s.visible(ctx, tx, a, cur); err != nil || !ok {
		return Team{}, orNotFound(err)
	}
	if err := s.gate.Require(ctx, a, atomTeamEdit, authz.Scope{TeamID: cur.ID}, false); err != nil {
		return Team{}, err
	}
	if cur.Version != in.ExpectedVersion {
		return Team{}, &ConflictError{Current: cur}
	}
	f, err := merge(cur, in)
	if err != nil {
		return Team{}, err
	}
	key, err := s.keyChange(ctx, tx, a, cur, in)
	if err != nil {
		return Team{}, err
	}
	if ok, err := s.store.Update(ctx, tx, a.WorkspaceID, cur.ID, cur.Version, f, key); err != nil || !ok {
		return Team{}, orConflict(err)
	}
	out, err := s.store.Get(ctx, tx, a.WorkspaceID, cur.ID, LockNone)
	if err != nil {
		return Team{}, err
	}
	return out, s.stageUpdate(ctx, tx, cur, out, f)
}

func orNotFound(err error) error {
	if err != nil {
		return err
	}
	return ErrNotFound
}

func orConflict(err error) error {
	if err != nil {
		return err
	}
	return ErrVersionConflict
}

// merge validates the patch and returns the final editable fields.
func merge(cur Team, in UpdateInput) (Fields, error) {
	f := Fields{Name: cur.Name, Description: cur.Description, Icon: cur.Icon, Color: cur.Color}
	var err error
	if in.Name != nil {
		if f.Name, err = cleanName(*in.Name); err != nil {
			return f, err
		}
	}
	for _, p := range []struct {
		path string
		in   *string
		dst  **string
		max  int
	}{{"description", in.Description, &f.Description, maxText}, {"icon", in.Icon, &f.Icon, maxMeta}, {"color", in.Color, &f.Color, maxMeta}} {
		if p.in == nil {
			continue
		}
		if *p.dst, err = cleanOpt(p.path, p.in, p.max); err != nil {
			return f, err
		}
	}
	return f, nil
}

func (s *Service) stageUpdate(ctx context.Context, tx db.Tx, before, after Team, f Fields) error {
	var changed []string
	for _, c := range []struct {
		name     string
		old, now any
	}{{"name", before.Name, f.Name}, {"description", before.Description, f.Description}, {"icon", before.Icon, f.Icon}, {"color", before.Color, f.Color}} {
		if !reflect.DeepEqual(c.old, c.now) {
			changed = append(changed, c.name)
		}
	}
	if len(changed) > 0 {
		if err := s.events.Emit(ctx, tx, evUpdated(before, after, changed)); err != nil {
			return err
		}
	}
	if before.Key == after.Key {
		return nil
	}
	var n int64
	if s.counts != nil {
		var err error
		if n, err = s.counts.CountByTeam(ctx, tx, after.WorkspaceID, after.ID); err != nil {
			return err
		}
	}
	return s.events.Emit(ctx, tx, evKeyChanged(after, before.Key, n))
}
