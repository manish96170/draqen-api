-- +module: kb
-- +phase: expand
-- Owner: F13 module (kb), unit F13-KB-07 (F13 RULE-7, 8.2 due publisher). The scheduled publication needs, at fire time, who scheduled it (the job re-runs the publish gates and the
-- permission check as that member) and a retry state, so that one article that keeps failing for a reason other than a gate (a database error, a lock timeout) cannot be claimed first
-- on every tick and starve the others (planning.claim_due_kb_publications has no lock and no backoff): publish_attempts counts the failed fires of the current schedule and
-- publish_first_due_at is the time the schedule was first due (the bound of the retry window). All three columns are NULL or 0 when nothing is scheduled; the service clears them with scheduled_publish_at.
-- Columns only: nullable, or a constant default (no table rewrite). The foreign key to workspace_members is NOT VALID and then VALIDATE, like owner_id in kb_core. No new index (the scan index
-- ix_kb_articles_scheduled_any exists) and no change to the claim function. Grants: the table grant of draqen_app already covers the columns.
-- +goose Up
ALTER TABLE kb_articles ADD COLUMN scheduled_by_id uuid;
ALTER TABLE kb_articles ADD COLUMN publish_attempts smallint NOT NULL DEFAULT 0;
ALTER TABLE kb_articles ADD COLUMN publish_first_due_at timestamptz;
ALTER TABLE kb_articles ADD CONSTRAINT fk_kb_articles_scheduled_by_id FOREIGN KEY (workspace_id, scheduled_by_id) REFERENCES workspace_members (workspace_id, user_id) NOT VALID;
ALTER TABLE kb_articles VALIDATE CONSTRAINT fk_kb_articles_scheduled_by_id;
