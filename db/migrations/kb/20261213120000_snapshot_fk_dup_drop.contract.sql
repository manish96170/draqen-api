-- +module: kb
-- +phase: contract
-- +depends: kb@20261210120400
-- Owner: F13 module (kb), written by F10 (F10-92 follow-up). Contract step of kb/20261210120400: that file added the ON DELETE CASCADE keys *_cascade to cycle_snapshots, project_snapshots
-- and doc_snapshots and could only make the original NO ACTION keys DEFERRABLE. The cascade keys now cover every case, so the three original keys are dropped:
-- fk_cycle_snapshots_cycle_id, fk_project_snapshots_project_id and fk_doc_snapshots_document_id. A parent delete still removes the snapshot rows (the cascade runs as the table owner,
-- draqen_app has no DELETE on the snapshots) and a snapshot still needs a parent of its own workspace.
-- +goose Up
ALTER TABLE cycle_snapshots DROP CONSTRAINT fk_cycle_snapshots_cycle_id;
ALTER TABLE project_snapshots DROP CONSTRAINT fk_project_snapshots_project_id;
ALTER TABLE doc_snapshots DROP CONSTRAINT fk_doc_snapshots_document_id;
