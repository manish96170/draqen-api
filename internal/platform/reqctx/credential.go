package reqctx

import "time"

// ExpiredAt reports whether the credential has expired at now. The expiry instant itself is expired; a zero ExpiresAt never expires.
func (c Credential) ExpiredAt(now time.Time) bool {
	return !c.ExpiresAt.IsZero() && !now.Before(c.ExpiresAt)
}
