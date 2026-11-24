// Package entitlements answers plan and license questions (F00 2.2 platform/entitlements, 06 13.5).
//
// Owner feature: F00. Implemented by U18. Resolution order: override(unexpired) > license payload > plan_entitlements > feature_registry default.
// Unknown keys fail closed (false). Cache 30 s TTL, jittered, invalidated by events. Frozen by U00: signatures only.
//
// PgLoader (pg_loader.go, U88) is the Postgres Source: registry, plan, overrides and licence/trial expiry in one read-only tenant transaction.
package entitlements
