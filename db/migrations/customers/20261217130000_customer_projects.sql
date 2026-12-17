-- +module: customers
-- +phase: expand
-- Owner: F14 module (customers) (F14-U-01, R-F14-6, data-model 05 section 3.12)
-- customer_projects: links a customer organisation to a project (Projects tab of the customer page, per-organisation roadmap shares). The foreign key to projects (planning, reached through the docs
-- dependency) and to customers are composite; both cascade, because the link is hard deleted on unlink, on customer purge and on project purge. linked_by_id keeps the user (05 user reference table: keep).
-- Customers and guests never read it: the restrictive member_type_guard allows only app.member_type = 'internal' (roadmap shares are rendered by the API). Grants (draqen_app only): SELECT, INSERT, UPDATE, DELETE.
-- +goose Up
CREATE TABLE customer_projects (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  customer_id uuid NOT NULL,
  project_id uuid NOT NULL,
  linked_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, customer_id, project_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_customer_projects_customer_id FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_customer_projects_project_id FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_customer_projects_linked_by_id FOREIGN KEY (linked_by_id) REFERENCES users (id)
);
CREATE INDEX ix_customer_projects_project_id ON customer_projects (workspace_id, project_id);
CREATE INDEX ix_customer_projects_linked_by_id ON customer_projects (linked_by_id);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON customer_projects FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE customer_projects ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_projects FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON customer_projects USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE POLICY member_type_guard ON customer_projects AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');

REVOKE ALL ON customer_projects FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON customer_projects TO draqen_app;
