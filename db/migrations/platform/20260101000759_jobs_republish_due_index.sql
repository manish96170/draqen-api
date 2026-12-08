-- +module: platform
-- +phase: expand
-- +notx
-- Owner: F00 (U120). tick-jobs publishes only due jobs (run_at <= now(), jobs_republish.go), so a delayed job is sent once it is due and never before. The filter
-- gets its own partial index: without it every sweep walks the delayed rows of ix_jobs_republish (created_at order). Built concurrently, outside a transaction.
-- +goose Up
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_jobs_republish_due ON jobs (run_at, created_at) WHERE state = 'queued' AND dispatched_at IS NULL;
