package cycles

import "time"

// ComputeState is RULE-6, the Go mirror of stateSQL in repo_sql.go (the two must agree; repo_state_dbtest_test.go checks it on the database).
//
// Cycle boundaries are absolute instants (normalised to team-local midnight when stored, RULE-2), so the comparison is on instants and a DST shift
// only changes the length of a day, never the order of the boundaries.
//
//	completed_at set (manual or early complete)  -> completed, at once, also before ends_at
//	now <  starts_at                             -> upcoming
//	now <  ends_at                               -> current
//	now <  cooldown_ends_at                      -> cooldown
//	otherwise                                    -> completed
//
// A cycle with a completed_at in the future of now (clock skew) is completed too: the completion row was committed.
func ComputeState(now time.Time, c Cycle) State {
	switch {
	case c.CompletedAt != nil:
		return StateCompleted
	case now.Before(c.StartsAt):
		return StateUpcoming
	case now.Before(c.EndsAt):
		return StateCurrent
	case now.Before(c.CooldownEndsAt):
		return StateCooldown
	}
	return StateCompleted
}

// Editable reports whether dates may still be patched (RULE-4: state upcoming or current).
func Editable(s State) bool { return s == StateUpcoming || s == StateCurrent }

// Deletable reports whether the cycle never started (RULE-5, first condition: starts_at > now); the zero-issues check is the service's.
func Deletable(now time.Time, c Cycle) bool { return c.StartsAt.After(now) }
