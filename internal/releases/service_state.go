package releases

import "time"

// transitions is the RULE-24 machine: planned -> in_progress -> released -> archived, plus planned -> released (direct), released -> in_progress
// (reopen) and archived -> released (unarchive). A state to itself is no change, not an edge. Any other pair is invalid_state_transition.
var transitions = map[State][]State{
	StatePlanned:    {StateInProgress, StateReleased},
	StateInProgress: {StateReleased},
	StateReleased:   {StateInProgress, StateArchived},
	StateArchived:   {StateReleased},
}

// CanTransition reports whether from -> to is an edge of the machine.
func CanTransition(from, to State) bool {
	for _, t := range transitions[from] {
		if t == to {
			return true
		}
	}
	return false
}

// StateChange is what entering a state does to the row: released stamps released_at and reopen clears it (RULE-24), archiving stamps
// archived_at and unarchiving clears it. Released reports that the released event fires (released_at newly stamped).
type StateChange struct {
	To                     State
	ReleasedAt, ArchivedAt Opt[time.Time]
	Released               bool
}

// ApplyTransition validates v.State -> to and returns its effects. A synced version (RULE-37) keeps the state of its source.
func ApplyTransition(now time.Time, v Version, to State) (StateChange, error) {
	if !to.Valid() || !CanTransition(v.State, to) {
		return StateChange{}, ErrInvalidTransition
	}
	if v.Origin == "synced" {
		return StateChange{}, ErrSyncedReadonly
	}
	c := StateChange{To: to}
	switch {
	case to == StateReleased && v.State == StateArchived:
		c.ArchivedAt = Opt[time.Time]{Set: true}
	case to == StateReleased:
		c.ReleasedAt, c.Released = Opt[time.Time]{Set: true, Val: &now}, true
	case to == StateInProgress && v.State == StateReleased:
		c.ReleasedAt = Opt[time.Time]{Set: true}
	case to == StateArchived:
		c.ArchivedAt = Opt[time.Time]{Set: true, Val: &now}
	}
	return c, nil
}
