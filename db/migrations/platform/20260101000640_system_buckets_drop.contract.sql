-- +module: platform
-- +phase: contract
-- +depends: platform@20260101000500, platform@20260101000520
-- Owner: F00 (U97). Contract step of the limiter roles work: the policy system_buckets (TO draqen_system, USING true) was inert since 520 revoked every
-- privilege of draqen_system on rate_limit_buckets, and an expand file may not drop it. The Postgres store reaches the table only through
-- ops.limiter_merge_bucket and ops.limiter_read_bucket (owner draqen_definer, policy limiter_definer), so nothing reads the policy any more.
-- +goose Up
DROP POLICY system_buckets ON rate_limit_buckets;
