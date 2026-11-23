// Package ratelimit admits and settles requests against leaky-bucket request and complexity limits (F00 2.2, 12-api-conventions section 8, 06 13.8).
//
// Owner feature: F00. Implemented by U19. Errors: RateLimited and CostExceeded (both 429, cost_exceeded is never retried).
// Failure policy D-F00-5: fail open for authenticated, fail closed for unauthenticated writes. Frozen by U00: signatures only.
package ratelimit
