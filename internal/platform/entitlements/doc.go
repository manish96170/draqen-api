// Package entitlements answers plan and license questions (F00 2.2 platform/entitlements, 06 13.5).
//
// Owner feature: F00. Implemented by U18. Resolution order: override(unexpired) > license payload > plan_entitlements > feature_registry default.
// Unknown keys fail closed (false). Cache 30 s TTL, jittered, invalidated by events. Frozen by U00: signatures only.
//
// PgLoader (pg_loader.go, U88) is the Postgres Source: registry, plan, overrides and plan lifecycle in one read-only tenant transaction (pg_plan.go): active ends at valid_until, trialing at trial_ends_at, past_due and grace
// keep the plan for grace_days after valid_until (row value, else the loader setting WithGraceDays, default DefaultGraceDays = 14), canceled
// until cancel_effective_at, expired is Free. Snapshot.Expires carries the next change so the cache reads through at the boundary. The signed
// licence payload (licenses table, SYS-ONLY) is NOT read here: that needs the system-role path of U58 and the F25 licensing verifier.
package entitlements
