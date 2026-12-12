-- +module: cycles
-- +phase: expand
-- Owner: F11 module, written by F06 (F06-01 follow-up, data-model 04 cycle_completion_items, base migrations note 5.3b). cycle_completion_items.prev_status_id -> statuses, NOT VALID then VALIDATE
-- in one transaction (statuses belongs to module workflow, which sorts before cycles, but the column is created here, so the key could not be created by 20261210080200_deferred_fks.sql).
-- ON DELETE: the data model states no rule for this historical pointer; statuses are never hard deleted (no DELETE grant), so the stricter NO ACTION reading is taken (RESTRICT, as issues.status_id).
-- The partial index ix_cycle_completion_items_prev_status_id (workspace_id, prev_status_id) WHERE prev_status_id IS NOT NULL supports the key. A null pointer is allowed (MATCH SIMPLE).
-- Grants: none (constraints only).
-- +goose Up
ALTER TABLE cycle_completion_items ADD CONSTRAINT fk_cycle_completion_items_prev_status_id FOREIGN KEY (workspace_id, prev_status_id) REFERENCES statuses (workspace_id, id) ON DELETE RESTRICT NOT VALID;
ALTER TABLE cycle_completion_items VALIDATE CONSTRAINT fk_cycle_completion_items_prev_status_id;
