// Package runtimeschema holds the tests of the platform runtime tables migration (20260101000300_platform_runtime.sql, F00-U81): jobs,
// job_kinds, daily_job_runs, idempotency_keys, plans, feature_registry, plan_entitlements, workspace_plans, workspace_entitlement_overrides,
// usage_counters, rate_limit_buckets, rate_limit_overrides, api_usage_hourly, feature_flags and instance_config. The package has no code;
// the DDL is db/migrations/platform and its owner is F00. U14, U17, U18 and U19 test against this schema and must not create copies of it.
package runtimeschema
