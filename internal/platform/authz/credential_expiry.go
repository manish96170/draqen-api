package authz

import (
	"strconv"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// planUntil is the hard expiry of a memoised plan: the earliest of the membership, the assignments and the credential; zero means none.
// The 60 s cap (MaxTTL) is applied by putUntil, so the entry lives until the earliest of the four bounds.
func (r *run) planUntil() time.Time {
	first := r.firstExpiry()
	if c := r.actor.Credential.ExpiresAt; !c.IsZero() && (first.IsZero() || c.Before(first)) {
		first = c
	}
	return first
}

// enterLive is enter behind the credential expiry check, so system actors and instance admins are bound by it too. The transaction
// boundary check still runs first. An expired credential is "credential_scope" (the closed reason list has no expiry reason).
func (r *run) enterLive() (Decision, bool, error) {
	if r.actor.Credential.ExpiredAt(r.e.d.Clock.Now()) {
		if err := r.txGuard(); err != nil {
			return Decision{}, true, err
		}
		r.step("5.credential")
		return r.deny("credential_scope"), true, nil
	}
	return r.enter()
}

// expiryKey makes the credential expiry part of the plan key: credentials with different expiry never share a cache entry.
func expiryKey(c reqctx.Credential) string {
	if c.ExpiresAt.IsZero() {
		return "|"
	}
	return "|" + strconv.FormatInt(c.ExpiresAt.UnixNano(), 10)
}
