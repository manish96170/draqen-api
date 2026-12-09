-- +module: identity
-- +phase: expand
-- +notx
-- Owner: F02 (F02-48, data-model 01 section 9 step 16). The large and partial indexes that the data model builds once volume exists, created CONCURRENTLY outside a
-- transaction: the trigram indexes of the people pickers (users name and email, 3.2), the Members list sort and filter indexes, the seat counting index and the cross-tenant
-- "my workspaces" index of workspace_members (3.9), and users (lower(name), id) for the keyset paging of the directory (F02 request).
-- pg_trgm is installed by the first file of this module.
-- +goose Up
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_users_name_trgm ON users USING gin (name gin_trgm_ops);
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_users_email_trgm ON users USING gin (email gin_trgm_ops);
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_users_name_keyset ON users (lower(name), id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_workspace_members_filter ON workspace_members (workspace_id, status, member_type, role_id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_workspace_members_active ON workspace_members (workspace_id, last_active_at DESC NULLS LAST, id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_workspace_members_expiry ON workspace_members (workspace_id, member_type, expires_at) WHERE expires_at IS NOT NULL AND status = 'active';
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_workspace_members_user ON workspace_members (user_id, status);
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_workspace_members_seat ON workspace_members (workspace_id, member_type) WHERE counts_as_seat;
