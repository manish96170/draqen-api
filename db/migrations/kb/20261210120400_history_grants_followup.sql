-- +module: kb
-- +phase: expand
-- Owner: F13 module (kb), written by F10 (F10-92 follow-up, owner decision of 2026-12-10). F10-92 granted draqen_app DELETE on the history tables and the KB stats; this file narrows it (the earlier
-- files are immutable). draqen_app loses DELETE on every versions and snapshots table of the F10 modules (cycle_snapshots, project_snapshots, saved_view_versions, document_versions, doc_snapshots,
-- kb_article_versions) and on kb_feedback. Purge of these rows is a retention job (F22) and not an application path; no retention role exists yet, so until F22 lands a purge is owner-run.
-- A parent purge must still be possible: the snapshot tables whose parent has no cascade (cycle_snapshots, project_snapshots, doc_snapshots) get a second foreign key ON DELETE CASCADE
-- (a cascade runs as the table owner, so draqen_app needs no DELETE on the child), like document_versions, kb_article_versions and saved_view_versions. An expand file may not drop the old
-- NO ACTION key, so it is made DEFERRABLE INITIALLY DEFERRED instead: its check runs at commit, after the cascade removed the rows. A later contract file drops the three old keys.
-- kb_daily_stats and kb_article_stats_daily are rollup tables: draqen_app keeps SELECT only and draqen_rollup becomes their writer, as for the analytics rollups.
-- kb_public_search keeps its owner and grants and gets the closed search path pg_catalog, pg_temp (its body is schema qualified).
-- The kb module is declared after every module whose table is named here (and now depends on them), so the plan order puts this file last.
-- +goose Up
REVOKE DELETE ON cycle_snapshots, project_snapshots, saved_view_versions, document_versions, doc_snapshots, kb_article_versions, kb_feedback FROM draqen_app;

REVOKE INSERT, UPDATE, DELETE ON kb_article_stats_daily, kb_daily_stats FROM draqen_app;

GRANT SELECT, INSERT, UPDATE, DELETE ON kb_article_stats_daily, kb_daily_stats TO draqen_rollup;

ALTER TABLE cycle_snapshots ADD CONSTRAINT fk_cycle_snapshots_cycle_id_cascade FOREIGN KEY (workspace_id, cycle_id) REFERENCES cycles (workspace_id, id) ON DELETE CASCADE NOT VALID;
ALTER TABLE cycle_snapshots VALIDATE CONSTRAINT fk_cycle_snapshots_cycle_id_cascade;
ALTER TABLE cycle_snapshots ALTER CONSTRAINT fk_cycle_snapshots_cycle_id DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE project_snapshots ADD CONSTRAINT fk_project_snapshots_project_id_cascade FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE NOT VALID;
ALTER TABLE project_snapshots VALIDATE CONSTRAINT fk_project_snapshots_project_id_cascade;
ALTER TABLE project_snapshots ALTER CONSTRAINT fk_project_snapshots_project_id DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE doc_snapshots ADD CONSTRAINT fk_doc_snapshots_document_id_cascade FOREIGN KEY (workspace_id, document_id) REFERENCES documents (workspace_id, id) ON DELETE CASCADE NOT VALID;
ALTER TABLE doc_snapshots VALIDATE CONSTRAINT fk_doc_snapshots_document_id_cascade;
ALTER TABLE doc_snapshots ALTER CONSTRAINT fk_doc_snapshots_document_id DEFERRABLE INITIALLY DEFERRED;

ALTER FUNCTION kb_public_search(uuid, text, text, int) SET search_path = pg_catalog, pg_temp;
