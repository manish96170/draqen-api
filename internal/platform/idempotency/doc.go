// Package idempotency stores Idempotency-Key claims and replays (F00 2.2 platform/idempotency, 12-api-conventions section 6, D-01, R2-X3).
//
// Owner feature: F00. Implemented by U17. Key scope = workspace + credential + method + route template; 24 h; one key per logical mutation.
// Issue-family replay stores ids only and the handler re-reads under the caller's predicate. Batch claims record each committed chunk through Checkpoint in the chunk's tx, before events Seal. A claim is a lease with a fencing generation: a dead owner is replaced by Begin after the lease expires, and a stale owner is rejected on every write (ErrClaimLost). Reveal-once operations call Withhold, never Complete.
// Frozen by U00: signatures only.
package idempotency
