-- +module: docs
-- +phase: expand
-- Owner: F12 module (docs), written by F10 (F10-92, data-model 04 section 19 step 14; base migrations note 5.3, option (b)). cycles.review_document_id -> documents, NOT VALID then VALIDATE
-- in one transaction (cycles is an earlier module than docs; the parent is the later module). Grants: none (constraints only).
-- +goose Up
ALTER TABLE cycles ADD CONSTRAINT fk_cycles_review_document_id FOREIGN KEY (workspace_id, review_document_id) REFERENCES documents (workspace_id, id) NOT VALID;
ALTER TABLE cycles VALIDATE CONSTRAINT fk_cycles_review_document_id;
