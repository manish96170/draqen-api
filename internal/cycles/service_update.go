package cycles

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func started(code, path, msg string) *FieldError {
	return &FieldError{Path: path, Code: code, Message: msg}
}

// buildPatch validates a patch against the locked row (RULE-2, RULE-4) and returns the column changes and the names of the changed fields.
// Dates are normalised to team-local midnight; a field that equals the stored value is not a change.
func buildPatch(p TeamPolicy, cur Cycle, in UpdateInput) (Patch, []string, error) {
	var out Patch
	var changed []string
	name, desc, err := textPatch(in)
	if err != nil {
		return out, nil, err
	}
	out.Name, out.ClearName, out.Description, out.ClearDescription = name.v, name.clear, desc.v, desc.clear
	changed = appendIf(changed, "name", in.Name.Set && !sameText(cur.Name, name.v))
	changed = appendIf(changed, "description", in.Description.Set && !sameText(cur.Description, desc.v))
	s, e, cd, dch, err := datePatch(p, cur, in)
	if err != nil {
		return out, nil, err
	}
	if len(dch) > 0 {
		out.StartsAt, out.EndsAt, out.CooldownEndsAt = &s, &e, &cd
		changed = append(changed, dch...)
	}
	if in.CapacityUnit != nil && *in.CapacityUnit != cur.CapacityUnit {
		if cur.State != StateUpcoming {
			return out, nil, started("unit_locked", "capacity_unit", "The capacity unit can change only while the cycle is upcoming.")
		}
		out.CapacityUnit, changed = in.CapacityUnit, append(changed, "capacity_unit")
	}
	return out, changed, nil
}

func appendIf(l []string, name string, ok bool) []string {
	if ok {
		return append(l, name)
	}
	return l
}

func sameText(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

type textVal struct {
	v     *string
	clear bool
}

func textPatch(in UpdateInput) (n, d textVal, err error) {
	if in.Name.Set {
		if n.v, err = cleanText("name", maxName, in.Name.Val, true); err != nil {
			return n, d, err
		}
		n.clear = n.v == nil
	}
	if in.Description.Set {
		if d.v, err = cleanText("description", maxDescription, in.Description.Val, false); err != nil {
			return n, d, err
		}
		d.clear = d.v == nil
	}
	return n, d, nil
}

// datePatch applies RULE-4: dates only while upcoming or current, the start of a started cycle is locked, and the end may move but nothing else shifts.
func datePatch(p TeamPolicy, cur Cycle, in UpdateInput) (s, e, cd time.Time, changed []string, err error) {
	s, e, cd = cur.StartsAt, cur.EndsAt, cur.CooldownEndsAt
	if in.StartsAt == nil && in.EndsAt == nil && in.CooldownEndsAt == nil {
		return s, e, cd, nil, nil
	}
	if !Editable(cur.State) {
		return s, e, cd, nil, started("not_editable", "starts_at", "The dates of a cooldown or completed cycle cannot change.")
	}
	norm := func(t *time.Time, old time.Time, name string) time.Time {
		if t == nil {
			return old
		}
		n := LocalMidnight(p.Location, *t)
		if !n.Equal(old) {
			changed = append(changed, name)
		}
		return n
	}
	s, e, cd = norm(in.StartsAt, s, "starts_at"), norm(in.EndsAt, e, "ends_at"), norm(in.CooldownEndsAt, cd, "cooldown_ends_at")
	if cur.State == StateCurrent && !s.Equal(cur.StartsAt) {
		return s, e, cd, nil, started("started_start_locked", "starts_at", "The start of a started cycle cannot change.")
	}
	return s, e, cd, changed, checkDates(s, e, cd)
}

// Update locks the cycle, applies a patch and stages cycle.updated (RULE-4). expected_version, when given, must equal the stored version
// (ErrVersionConflict carrying the stored row otherwise). A patch that changes nothing returns the row and stages nothing. A date change takes the
// team lock and checks the overlap against the other cycles first.
func (s *Cycles) Update(ctx context.Context, tx db.Tx, id uuid.UUID, in UpdateInput) (Result, error) {
	a, err := actorOf(ctx)
	if err != nil {
		return Result{}, err
	}
	dates := in.StartsAt != nil || in.EndsAt != nil || in.CooldownEndsAt != nil
	cur, err := s.store.Lock(ctx, tx, a.WorkspaceID, id)
	if err != nil {
		return Result{}, err
	}
	if dates {
		if err := s.store.LockTeam(ctx, tx, cur.TeamID); err != nil {
			return Result{}, err
		}
	}
	verr := s.visible(ctx, tx, a, cur.TeamID)
	var pol TeamPolicy
	var perr error
	if dates {
		pol, perr = s.policy.Team(ctx, tx, a.WorkspaceID, cur.TeamID)
	}
	if err := s.gate.Require(ctx, a, atomCycleManage, authz.Scope{TeamID: cur.TeamID}, true); err != nil {
		return Result{}, err
	}
	if verr != nil {
		return Result{}, verr
	}
	if perr != nil {
		return Result{}, perr
	}
	if in.Expected != nil && *in.Expected != cur.Version {
		return Result{}, &ConflictError{Current: cur}
	}
	return s.apply(ctx, tx, pol, cur, in)
}

func (s *Cycles) apply(ctx context.Context, tx db.Tx, pol TeamPolicy, cur Cycle, in UpdateInput) (Result, error) {
	p, changed, err := buildPatch(pol, cur, in)
	if err != nil {
		return Result{}, err
	}
	if len(changed) == 0 {
		return Result{Cycle: cur}, nil
	}
	if p.StartsAt != nil {
		if id, found, err := s.store.FindOverlap(ctx, tx, cur.WorkspaceID, cur.TeamID, *p.StartsAt, *p.CooldownEndsAt, cur.ID); err != nil {
			return Result{}, err
		} else if found {
			return Result{}, &OverlapError{ConflictingID: id}
		}
	}
	next, err := s.store.Update(ctx, tx, cur.WorkspaceID, cur.ID, cur.Version, p)
	if err != nil {
		return Result{}, err
	}
	return Result{Cycle: next}, s.stage(ctx, tx, evUpdated(cur, next, changed))
}
