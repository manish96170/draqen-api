package clock

import "math/rand/v2"

// Jitter returns a uniform random number in [0, 1) for retry back-off. It lives here because RULE-25 allows randomness only in
// clock and ids; callers inject a deterministic function in tests.
func Jitter() float64 { return rand.Float64() } //nolint:gosec // G404: not security sensitive: jitter or deterministic seeded test ids
