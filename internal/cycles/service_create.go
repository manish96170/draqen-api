package cycles

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// prepare validates a create request (RULE-2) and builds the insert input except the id and the number.
func prepare(p TeamPolicy, in CreateInput) (NewCycle, error) {
	s, e, cd, err := createDates(p, in)
	if err != nil {
		return NewCycle{}, err
	}
	name, err := cleanText("name", maxName, in.Name, true)
	if err != nil {
		return NewCycle{}, err
	}
	desc, err := cleanText("description", maxDescription, in.Description, false)
	if err != nil {
		return NewCycle{}, err
	}
	return NewCycle{TeamID: in.TeamID, Name: name, Description: desc, StartsAt: s, EndsAt: e, CooldownEndsAt: cd, CapacityUnit: UnitPoints}, nil
}

// Create inserts a cycle of a team that has cycles enabled and stages cycle.created. It takes the team lock, finds the overlap itself (so the problem
// names the other cycle) and allocates max+1 under the lock; the database constraints are the backstop (23P01, 23505 retried once, RULE-3).
func (s *Cycles) Create(ctx context.Context, tx db.Tx, in CreateInput) (Result, error) {
	a, err := actorOf(ctx)
	if err != nil {
		return Result{}, err
	}
	verr := s.visible(ctx, tx, a, in.TeamID)
	pol, perr := s.policy.Team(ctx, tx, a.WorkspaceID, in.TeamID)
	if err := s.gate.Require(ctx, a, atomCycleManage, authz.Scope{TeamID: in.TeamID}, false); err != nil {
		return Result{}, err
	}
	if verr != nil {
		return Result{}, orTeamTarget(verr)
	}
	if perr != nil {
		return Result{}, perr
	}
	if !pol.Enabled {
		return Result{}, ErrDisabled
	}
	nc, err := prepare(pol, in)
	if err != nil {
		return Result{}, err
	}
	nc.WorkspaceID = a.WorkspaceID
	if a.UserID != uuid.Nil {
		nc.CreatedByID = &a.UserID
	}
	if err := s.store.LockTeam(ctx, tx, in.TeamID); err != nil {
		return Result{}, err
	}
	c, err := s.insert(ctx, tx, nc)
	if err != nil {
		return Result{}, err
	}
	return Result{Cycle: c}, s.stage(ctx, tx, evCreated(c, "manual"))
}

func orTeamTarget(err error) error {
	if errors.Is(err, ErrNotFound) {
		return ErrTeamTarget
	}
	return err
}

// insert numbers and writes the cycle under the held team lock. The check before the write gives the problem its conflicting id; a writer that
// skips the lock still fails on the constraint (ErrOverlap without an id). A taken number (a writer outside the lock) is retried once with a
// fresh number inside a savepoint, because a failed statement would abort the transaction (RULE-3).
func (s *Cycles) insert(ctx context.Context, tx db.Tx, nc NewCycle) (Cycle, error) {
	id, found, err := s.store.FindOverlap(ctx, tx, nc.WorkspaceID, nc.TeamID, nc.StartsAt, nc.CooldownEndsAt, uuid.Nil)
	if err != nil {
		return Cycle{}, err
	}
	if found {
		return Cycle{}, &OverlapError{ConflictingID: id}
	}
	nc.ID = newID()
	for attempt := 0; ; attempt++ {
		if nc.Number, err = s.store.NextNumber(ctx, tx, nc.WorkspaceID, nc.TeamID); err != nil {
			return Cycle{}, err
		}
		c, err := s.store.InsertNumbered(ctx, tx, nc)
		if !errors.Is(err, ErrNumberTaken) || attempt > 0 {
			return c, err
		}
	}
}
