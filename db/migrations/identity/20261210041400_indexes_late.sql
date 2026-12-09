-- +module: identity
-- +phase: expand
-- +notx
-- Owner: F02 (F02-48, step 16). The large list indexes of data-model 01, built CONCURRENTLY after the tables exist: the Members list filters and sort orders of
-- workspace_members (3.9) and the name keyset of users (F02 request). The two trigram indexes of users (name, email) are NOT created: no migration installs pg_trgm
-- (open question, the same one as the glossary term index of 20260101000720). IF NOT EXISTS makes a repair run after a failed build safe.
-- +goose Up

CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_workspace_members_list ON workspace_members (workspace_id, status, member_type, role_id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_workspace_members_active ON workspace_members (workspace_id, last_active_at DESC NULLS LAST, id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_users_name ON users (lower(name), id);
