-- +module: config
-- +phase: expand
-- +notx
-- Owner: F03 (F03-37, data-model 03 section 12 step 14). The indexes the data model builds once there is data, created CONCURRENTLY outside a transaction: the GIN index on
-- field_configs.required_status_ids (status deletion impact, 3.11) and the expression index that serves config.resolve_custom_domain() (host lookup of active domains, 3.25).
-- The SECURITY DEFINER function itself is in the previous file: a -- +notx file may hold index statements only.
-- +goose Up
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_field_configs_required_status_ids ON field_configs USING gin (required_status_ids);
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_custom_domains_resolve ON custom_domains ((hostname::text)) WHERE status = 'active';
