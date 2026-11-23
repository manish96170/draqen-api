// Package router holds the generated route table, Request/Response types, Registry and the fixed middleware chain (F00 2.2 platform/router).
//
// Owner feature: F00. Implemented by U08, U09, U17, U19. Chain order is fixed: recover, requestid, obs, bodycap, cors, auth, tenancy,
// ratelimit.pre, entitlement, idempotency, validate, handler, ratelimit.post, problem. Handlers call authz.Require themselves.
// Frozen by U00: signatures only.
package router
