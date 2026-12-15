-- +module: kb
-- +phase: expand
-- +notx
-- Owner: F13 module (kb), unit F13-KB-01 (data-model 04 14.3 and 14.5, F13 R-2, R-9, R-10). R-1 (kb_article_versions.source_version_id, review_hash, reviewed_human), the R-2 columns (kb_categories.path,
-- depth with the 1 to 3 check), R-5 (kb_sites domain_txt_token, domain_check_at, domain_status, renderer_state) and the workspace-wide review-due index already exist in 20261210120000_kb_core.
-- Added here, all built CONCURRENTLY outside a transaction: the unique path of a live category per (workspace_id, language) (R-2), the trigram index on lower(title) for short-query search (R-9; the
-- plain title index of kb_core stays until a contract file drops it) and the scheduler scan index without the status filter (R-10: a published article can carry a scheduled newer draft; the old
-- ix_kb_articles_scheduled is superseded and is dropped by a later contract file).
-- Risk: kb_categories.path is NOT NULL without default and nothing else makes it unique, so duplicate live (workspace_id, language, path) rows would make the unique index build fail. No handler writes
-- categories yet and the tables are empty at launch (data-model 04 3.3), but draqen_app already has INSERT on kb_categories, so duplicates could appear once a writer exists. On a populated database
-- with duplicates the unique index build fails closed (CONCURRENTLY leaves an invalid index, no data is changed; drop it and decide how to
-- rewrite paths: an owner decision, the lints refuse a DO block precheck).
-- +goose Up
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS ux_kb_categories_path ON kb_categories (workspace_id, language, path) WHERE deleted_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_kb_articles_title_lower_trgm ON kb_articles USING gin (lower(title) gin_trgm_ops);
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_kb_articles_scheduled_any ON kb_articles (scheduled_publish_at) WHERE scheduled_publish_at IS NOT NULL AND deleted_at IS NULL;
