-- +module: customers
-- +phase: expand
-- +notx
-- Owner: F14 module (customers) (F14-U-04, F14 8.2 list query, RULE-56)
-- The list keyset needs one index per (sort, direction) with the nulls last in both directions: ix_customers_arr_base_cents_id, ix_customers_last_activity_at_id and
-- ix_customers_health_score_id (F14-44) serve one direction each (arr and activity descending, health ascending); a backward scan of them would put the nulls first.
-- This file adds the opposite direction of those three, and the created_at order, which had no index. name and open_issue_count are served in both directions by the
-- forward and the backward scan of their F14-44 index.
-- +goose Up
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_customers_arr_base_cents_asc_id ON customers (workspace_id, arr_base_cents asc nulls last, id) WHERE deleted_at is null;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_customers_last_activity_at_asc_id ON customers (workspace_id, last_activity_at asc nulls last, id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_customers_health_score_desc_id ON customers (workspace_id, health_score desc nulls last, id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_customers_created_at_id ON customers (workspace_id, created_at desc, id);
