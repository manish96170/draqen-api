-- +module: customers
-- +phase: expand
-- Owner: F14 module (customers) (F14-44, data-model 05 section 13 step 3; base migrations note 5.3 and 5.5, option (b))
-- The foreign keys INTO customers from three earlier modules: docs (documents.customer_id), views (share_links.restrict_customer_id) and platform (glossaries.customer_id, B47-5). The docs and views
-- files of F10-92 and the platform translation file promised them here. NOT VALID and then VALIDATE. The delete action is NO ACTION: the purge job removes the scoped rows first. Grants: none.
-- +goose Up
ALTER TABLE documents ADD CONSTRAINT fk_documents_customer_id FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id) NOT VALID;
ALTER TABLE documents VALIDATE CONSTRAINT fk_documents_customer_id;
ALTER TABLE share_links ADD CONSTRAINT fk_share_links_restrict_customer_id FOREIGN KEY (workspace_id, restrict_customer_id) REFERENCES customers (workspace_id, id) NOT VALID;
ALTER TABLE share_links VALIDATE CONSTRAINT fk_share_links_restrict_customer_id;
ALTER TABLE glossaries ADD CONSTRAINT fk_glossaries_customer_id FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id) NOT VALID;
ALTER TABLE glossaries VALIDATE CONSTRAINT fk_glossaries_customer_id;
