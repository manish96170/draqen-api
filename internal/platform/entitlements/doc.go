// Package entitlements answers plan and license questions (F00 2.2 platform/entitlements, 06 13.5).
//
// Owner feature: F00. Implemented by U18. Resolution order: override(unexpired) > license payload > plan_entitlements > feature_registry default.
// Unknown keys fail closed (false). Cache 30 s TTL, jittered, invalidated by events. Frozen by U00: signatures only.
//
// PgLoader (pg_loader.go, U88) is the Postgres Source: registry, plan, overrides and plan lifecycle in one read-only tenant transaction (pg_plan.go): active ends at valid_until, trialing at trial_ends_at, past_due and grace
// keep the plan for grace_days after valid_until (row value, else the loader setting WithGraceDays, default DefaultGraceDays = 14), canceled
// until cancel_effective_at, expired is Free. Snapshot.Expires carries the next change so the cache reads through at the boundary. A licence-backed plan
// (source 'license' or a license_id) is Free unless the injected LicenseSource (the F25 verifier: the licenses table is SYS-ONLY) reports an
// active, unexpired licence; missing verifier, read error, inactive or expired licence all fall back to Free and call the fallback hook.
// The licence expiry is a cache boundary (Snapshot.Expires). LimitChecked is Limit with an error channel for callers that must not read
// a failure as "no limit".
package entitlements
