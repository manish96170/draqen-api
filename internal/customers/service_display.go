package customers

import (
	"context"
	"reflect"
	"sort"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// DisplayAPI is the display-settings part of the customer interface (handlers: not wired, see the HANDOFF).
type DisplayAPI interface {
	GetDisplaySettings(ctx context.Context, actor reqctx.Actor, team *uuid.UUID) (DisplayView, error)
	PutDisplaySettings(ctx context.Context, actor reqctx.Actor, in DisplayPatch) (DisplayView, error)
}

var _ DisplayAPI = (*Service)(nil)

func (s *Service) displayReady() error {
	if s.opt.Display == nil {
		return ErrNoDisplaySettings
	}
	return nil
}

func displayView(team *uuid.UUID, st DisplayState) DisplayView {
	scope := DisplayScopeWS
	if team != nil {
		scope = DisplayScopeTeam
	}
	return DisplayView{Scope: scope, TeamID: team, Values: st.Effective}
}

// GetDisplaySettings is getDisplaySettings: customer.read at workspace scope, the effective values with their source for the workspace or one team. A customer
// or guest actor is refused before any read (RULE-54: the values reveal the mode and the hide label).
func (s *Service) GetDisplaySettings(ctx context.Context, actor reqctx.Actor, team *uuid.UUID) (out DisplayView, err error) {
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	if err = s.displayReady(); err != nil {
		return out, err
	}
	ws, err := wsOf(actor)
	if err != nil {
		return out, err
	}
	err = s.db.Read(reqctx.WithActor(ctx, actor), func(ctx context.Context, q db.Querier) error {
		if err := s.authz.Require(ctx, actor, AtomRead, authz.Scope{}, false); err != nil {
			return err
		}
		st, err := s.opt.Display.LoadDisplay(ctx, q, ws, team, false)
		out = displayView(team, st)
		return err
	})
	return out, err
}

// PutDisplaySettings is putDisplaySettings (RULE-53): customer.visibility.manage, one transaction. LOCK ORDER: the hide label FOR KEY SHARE (step 4b) when a
// label is named, then the settings rows FOR UPDATE inside the port, then the write, and the audit last. The scope is checked first: a team write of the
// workspace-only keys is 422 team_scope_not_supported, a team grant never reaches the workspace scope. A patch that changes nothing is a no-op (no version,
// no audit, no event). The scope caches are dropped after the commit. The event for the workspace and team scope waits for QD-7 (DisplayEvents).
// Authorization runs before validation. KNOWN GAP (RULE-52, for the HANDOFF): a workspace- or team-level change (customers.visibility_mode, hide label) queues NO
// customer.visibility_recompute: the job is per customer and a workspace change would need a fan-out over every customer (and the per-customer payload carries
// that customer's Previous), which is not simple enough for this unit. Customer clients pick the change up at query time (evaluation is never cached beyond
// the scope TTL) but get no sync tombstones until a fan-out job exists (lane D follow-up). customers.visibility_mode cannot be cleared (null is 422): the
// workspace always has a mode, the default being org.
func (s *Service) PutDisplaySettings(ctx context.Context, actor reqctx.Actor, in DisplayPatch) (out DisplayView, err error) {
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	if err = s.displayReady(); err != nil {
		return out, err
	}
	written := false
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		out, written, err = s.putDisplay(ctx, tx, actor, ws, in)
		return err
	})
	if err == nil && written && s.opt.Scopes != nil {
		s.opt.Scopes.InvalidateWorkspace(actor.WorkspaceID)
	}
	return out, err
}

func (s *Service) putDisplay(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, in DisplayPatch) (DisplayView, bool, error) {
	if err := s.requireDisplayScope(ctx, actor, in); err != nil { // authorization first: a denied actor learns nothing from a 422
		return DisplayView{}, false, err
	}
	vals, err := validateDisplayPatch(in)
	if err != nil {
		return DisplayView{}, false, err
	}
	if in.TeamID != nil { // the port's foreign key would also refuse a foreign team, but as a 500; a clear 422 here
		if missing, err := s.store.MissingIDs(ctx, tx, ws, "team", []uuid.UUID{*in.TeamID}); err != nil {
			return DisplayView{}, false, err
		} else if len(missing) > 0 {
			return DisplayView{}, false, fieldErr("team_id", CodeFilterIDNotFound, "The team does not exist.")
		}
	}
	if id, ok := vals[KeyHideLabelID].(string); ok {
		label, _ := uuid.Parse(id)
		if found, err := s.store.LabelKeyShare(ctx, tx, ws, label); err != nil {
			return DisplayView{}, false, err
		} else if !found {
			return DisplayView{}, false, LabelNotFound()
		}
	}
	cur, err := s.opt.Display.LoadDisplay(ctx, tx, ws, in.TeamID, true)
	if err != nil {
		return DisplayView{}, false, err
	}
	before, after, names := diffDisplay(cur.Own, vals)
	if len(names) == 0 {
		return displayView(in.TeamID, cur), false, nil
	}
	ver, err := s.opt.Display.SaveDisplay(ctx, tx, ws, in.TeamID, vals)
	if err != nil {
		return DisplayView{}, false, err
	}
	next, err := s.opt.Display.LoadDisplay(ctx, tx, ws, in.TeamID, false)
	if err != nil {
		return DisplayView{}, false, err
	}
	ch := DisplayChange{Scope: displayView(in.TeamID, next).Scope, TeamID: in.TeamID, Before: before, After: after, Changed: names}
	return displayView(in.TeamID, next), true, s.finishDisplay(ctx, tx, ws, ch, ver)
}

// requireDisplayScope: workspace scope needs the workspace grant of customer.visibility.manage; team scope accepts a grant on that team only.
func (s *Service) requireDisplayScope(ctx context.Context, actor reqctx.Actor, in DisplayPatch) error {
	sc := authz.Scope{}
	if in.TeamID != nil {
		sc.TeamID = *in.TeamID
	}
	return s.authz.Require(ctx, actor, AtomVisibilityManage, sc, false)
}

// diffDisplay compares the patch with the values set at the scope; before and after hold the touched keys only (nil = not set).
func diffDisplay(own, vals map[string]any) (before, after map[string]any, names []string) {
	before, after = map[string]any{}, map[string]any{}
	for k, v := range vals {
		if reflect.DeepEqual(own[k], v) || own[k] == nil && v == nil {
			continue
		}
		before[k], after[k] = own[k], v
		names = append(names, k)
	}
	sort.Strings(names)
	return before, after, names
}
