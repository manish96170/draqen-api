-- +module: kb
-- +phase: expand
-- +notx
-- Owner: F13 module (kb), unit F13-KB-07. Supports the foreign key fk_kb_articles_scheduled_by_id (delete or change of a member checks the referencing rows); partial, because almost every article has no scheduler.
-- +goose Up
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_kb_articles_scheduled_by_id ON kb_articles (workspace_id, scheduled_by_id) WHERE scheduled_by_id IS NOT NULL;
