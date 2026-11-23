// Package tenantcache builds tenant-scoped cache keys (F00 section 16.2, multi-company-deployment.md sections 4.1 row 9 and 9, test N4).
//
// Owner feature: F00. Signatures frozen by U73 (follow-up of the U42 review, M01); consumed by U48 (tenant KMS and cache keys) and by the
// cachekeylint of U52, which rejects cache keys not built here. A change to a signature needs a PR to the F00 owners. No cloud types (ADR-014).
//
// Rules: every key starts with the workspace id, so a cache can never serve one company's entry to another (N4: no hit across companies).
// Epoch invalidation: a cache whose entry depends on the placement epoch (multi-company-deployment.md section 4.2) passes the epoch as a part,
// for example strconv.FormatInt(p.Epoch, 10); a moved company then gets new keys and the old entries are never read. There is no global
// state and no mode switch: the tests-versus-production behaviour is two functions, MustKey (panics) and Key (error key).
//
// Spec status (PROPOSALS awaiting owner confirmation, not owner decisions):
//   - MustKey is part of the spec. It is the panicking form for tests and start-up; Key is the production form and never panics.
//   - IsErrorKey, Prefix and ErrorMarker are UNAPPROVED EXTRAS (not named in F00 16.2). They exist only so the cache boundary can refuse
//     error keys and may be removed or renamed by the F00 owners. There is a single implementation, in api.go.
//
// CONTRACT for the cache boundary (U48 tenant cache, U52 cachekeylint): a cache MUST reject any key for which IsErrorKey is true, on both
// reads and writes, because a string key alone can never guarantee a miss. testkit.AssertRejectsErrorKeys checks this for a cache under test.
package tenantcache
