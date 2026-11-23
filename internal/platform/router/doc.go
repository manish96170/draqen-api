// Package router holds the generated route table, Request/Response types, Registry and the fixed middleware chain (F00 2.2 platform/router).
//
// Owner feature: F00. Implemented by U08, U09, U17, U19. Chain order is fixed: recover, requestid, obs, bodycap, cors, auth, tenancy,
// ratelimit.pre, entitlement, idempotency, validate, handler, ratelimit.post, problem. Handlers call authz.Require themselves.
// U08 owns recover, requestid, obs, bodycap, cors and problem (the innermost wrapper: it renders the handler error so every outer layer
// sees a response); a request that matches no route runs only the first five. Problems are rendered by apperr.Policy through
// Deps.Problem; the code list is closed (apperr.AllCodes), an unknown code is the generic internal error.
// Frozen by U00: signatures only; Deps gained fields in U08.
package router
