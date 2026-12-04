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

// enterLive is enter followed by the credential expiry check, so system actors and instance admins are bound by it too. The transaction
// boundary (txGuard, as in Plan) and the workspace errors of enter keep their precedence. An expired credential is "credential_scope"
// (the closed reason list has no expiry reason).
func (r *run) enterLive() (Decision, bool, error) {
	if err := r.txGuard(); err != nil {
		return Decision{}, true, err
	}
	d, stop, err := r.enter()
	if err != nil || !r.credExpired() {
		return d, stop, err
	}
	r.step("5.credential")
	return r.deny("credential_scope"), true, nil
}

// credExpired reads the clock afresh: resolution may block (loads, entitlement checks) after the first check.
func (r *run) credExpired() bool { return r.actor.Credential.ExpiredAt(r.e.d.Clock.Now()) }

// live is the last step before an allow leaves the engine: a credential that expired during resolution turns it into a deny.
func (r *run) live(d Decision) Decision {
	if d.Allow && r.credExpired() {
		r.step("5.credential")
		return r.deny("credential_scope")
	}
	return d
}

// expiryKey makes the credential expiry part of the plan key: credentials with different expiry never share a cache entry.
func expiryKey(c reqctx.Credential) string {
	if c.ExpiresAt.IsZero() {
		return "|"
	}
	return "|" + strconv.FormatInt(c.ExpiresAt.Unix(), 10) + "." + strconv.Itoa(c.ExpiresAt.Nanosecond())
}
