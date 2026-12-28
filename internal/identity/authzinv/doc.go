// Package authzinv is the transactional authorization invalidation of F02-04 (F02 8.2, RULE-62).
//
// MarkDirty collects, per transaction, what an access change touched. At commit one before-commit hook raises the epochs once (authzepoch.Bump,
// lock-order step 7) and stages ONE authz.invalidated event, whatever the number of mutations. A rollback runs no hook, so nothing is bumped
// or emitted. The event carries a change_log row on the sys channel (the SSE feed of the workspace) and a consumer drops the local caches of
// every node when the event is delivered.
//
// File names deviate from the unit row (dirty, commit_hook, sse) because the smallfiles lint allows only service_ names for module files:
// service_dirty.go, service_commit.go and service_sse.go carry them.
//
// Ordering: the hook must run before events.Unit seals the transaction (the sync_id is the last allocation), and hooks run in registration order.
// MarkDirty and Begin register it, and each also creates the transaction's events unit after it, so the unit's flush runs later. A hook that finds
// the unit already sealed fails the commit (ErrSealedFirst) instead of bumping out of lock order; call Begin first in such a transaction.
package authzinv
