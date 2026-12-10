-- +module: issues
-- +phase: expand
-- +notx
-- Owner: F04 (F04-U50, data-model 02 section 11 step 014). The partial index of files.importance (3.18, P02.3) and the foreign-key support index of files.marked_by_id.
-- The columns importance (default 'normal'), marked_by_id and marked_at, their check and the member foreign key are part of the CREATE TABLE of files in the files and comments
-- file: step 014 of the data model adds them to a table that has not shipped, and migrationlint allows an index on an existing table only CONCURRENTLY in a notx file, which may
-- hold nothing but index statements. Expand only, no backfill.
-- +goose Up
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_files_importance ON files (workspace_id, importance, created_at) WHERE importance <> 'normal' AND status = 'uploaded';
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_files_marked_by_id ON files (workspace_id, marked_by_id) WHERE marked_by_id IS NOT NULL;
