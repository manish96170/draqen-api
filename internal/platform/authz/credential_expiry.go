package authz

import "time"

// planUntil is the hard expiry of a memoised plan: the earliest of the membership, the assignments and the credential; zero means none.
// The 60 s cap (MaxTTL) is applied by putUntil, so the entry lives until the earliest of the four bounds.
func (r *run) planUntil() time.Time {
	first := r.firstExpiry()
	if c := r.actor.Credential.ExpiresAt; !c.IsZero() && (first.IsZero() || c.Before(first)) {
		first = c
	}
	return first
}
