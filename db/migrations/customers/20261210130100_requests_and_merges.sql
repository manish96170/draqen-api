-- +module: customers
-- +phase: expand
-- Owner: F14 module (customers) (F14-44, data-model 05 section 13 step 4)
-- customer_requests (3.6), customer_request_issues (3.7), customer_merges (3.9) and customer_merge_items (3.10). customer_requests.source_email_message_id has no foreign key here: email_messages
-- belongs to the email module, which runs later; the email module adds the constraint (option (b)). customer_merge_items has no workspace_id in the data model; it gets one (and a surrogate id) for the tenant
-- policy, with a composite key to its merge. The merge history is append-only for draqen_app (customer_merges SELECT, INSERT, UPDATE; customer_merge_items SELECT, INSERT); a deleted customer
-- removes its merges (ON DELETE CASCADE of the history foreign keys).
-- Grants (draqen_app only): requests and links SELECT, INSERT, UPDATE, DELETE.
-- +goose Up
CREATE TABLE customer_requests (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  customer_id uuid NOT NULL,
  contact_id uuid,
  source text NOT NULL DEFAULT 'manual',
  source_ref text,
  source_email_message_id uuid,
  title text,
  body_json jsonb NOT NULL,
  body_text text NOT NULL,
  state text NOT NULL DEFAULT 'open',
  needs_priority smallint,
  created_by_type text NOT NULL DEFAULT 'user',
  created_by_id uuid,
  origin text NOT NULL DEFAULT 'native',
  external_ref text,
  search tsvector GENERATED ALWAYS AS (to_tsvector('simple', coalesce(title, '') || ' ' || body_text)) STORED,
  archived_at timestamptz,
  deleted_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (source IN ('manual', 'email', 'call', 'slack', 'api', 'portal', 'import')),
  CHECK (state IN ('open', 'addressed', 'declined')),
  CHECK (needs_priority BETWEEN 0 AND 4),
  CHECK (created_by_type IN ('user', 'rule', 'app', 'import', 'system')),
  CHECK (origin IN ('native', 'imported', 'synced')),
  CHECK (char_length(title) <= 200),
  CONSTRAINT fk_customer_requests_contact_id FOREIGN KEY (workspace_id, contact_id) REFERENCES customer_contacts (workspace_id, id) ON DELETE SET NULL (contact_id),
  CONSTRAINT fk_customer_requests_customer_id FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ix_customer_requests_customer_id_created_at_id ON customer_requests (customer_id, created_at desc, id desc) WHERE deleted_at is null;
CREATE INDEX ix_customer_requests_state_created_at ON customer_requests (workspace_id, state, created_at desc);
CREATE INDEX ix_customer_requests_contact_id ON customer_requests (contact_id);
CREATE INDEX ix_customer_requests_source_email_message_id ON customer_requests (source_email_message_id);
CREATE INDEX ix_customer_requests_search ON customer_requests USING gin (search);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON customer_requests FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE customer_request_issues (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  request_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  customer_id uuid NOT NULL,
  linked_by_id uuid,
  linked_at timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (request_id, issue_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_customer_request_issues_customer_id FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id),
  CONSTRAINT fk_customer_request_issues_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_customer_request_issues_request_id FOREIGN KEY (workspace_id, request_id) REFERENCES customer_requests (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_customer_request_issues_linked_by_id FOREIGN KEY (linked_by_id) REFERENCES users (id)
);
CREATE INDEX ix_customer_request_issues_issue_id ON customer_request_issues (workspace_id, issue_id);
CREATE INDEX ix_customer_request_issues_customer_id_issue_id ON customer_request_issues (workspace_id, customer_id, issue_id);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON customer_request_issues FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE customer_merges (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  source_customer_id uuid NOT NULL,
  target_customer_id uuid NOT NULL,
  performed_by_id uuid NOT NULL,
  performed_at timestamptz NOT NULL DEFAULT now(),
  undo_until timestamptz NOT NULL DEFAULT now() + interval '7 days',
  state text NOT NULL DEFAULT 'running',
  error text,
  progress jsonb NOT NULL DEFAULT '{}',
  undone_at timestamptz,
  undone_by_id uuid,
  source_snapshot jsonb NOT NULL,
  field_choices jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (state IN ('running', 'merged', 'undoing', 'undone', 'finalized', 'failed')),
  CHECK (source_customer_id <> target_customer_id),
  CHECK (jsonb_typeof(progress) = 'object'),
  CONSTRAINT fk_customer_merges_source_customer_id FOREIGN KEY (workspace_id, source_customer_id) REFERENCES customers (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_customer_merges_target_customer_id FOREIGN KEY (workspace_id, target_customer_id) REFERENCES customers (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_customer_merges_performed_by_id FOREIGN KEY (performed_by_id) REFERENCES users (id),
  CONSTRAINT fk_customer_merges_undone_by_id FOREIGN KEY (undone_by_id) REFERENCES users (id)
);
CREATE INDEX ix_customer_merges_state_undo_until ON customer_merges (workspace_id, state, undo_until);
CREATE INDEX ix_customer_merges_target_customer_id ON customer_merges (target_customer_id);
CREATE INDEX ix_customer_merges_source_customer_id ON customer_merges (source_customer_id);
CREATE UNIQUE INDEX ux_customer_merges_live_source ON customer_merges (workspace_id, source_customer_id) WHERE state IN ('running', 'merged', 'undoing');
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON customer_merges FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE customer_merge_items (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  merge_id uuid NOT NULL,
  entity_type text NOT NULL,
  entity_id uuid NOT NULL,
  PRIMARY KEY (merge_id, entity_type, entity_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (entity_type IN ('contact', 'domain', 'request', 'note', 'issue_reporter', 'member', 'join_rule', 'role_assignment', 'request_issue', 'issue_share', 'project_link', 'csat_survey', 'external_ref', 'csat_response')),
  CONSTRAINT fk_customer_merge_items_merge_id FOREIGN KEY (workspace_id, merge_id) REFERENCES customer_merges (workspace_id, id) ON DELETE CASCADE
);

REVOKE ALL ON customer_requests, customer_request_issues, customer_merges, customer_merge_items FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON customer_requests, customer_request_issues TO draqen_app;
GRANT SELECT, INSERT, UPDATE ON customer_merges TO draqen_app;
GRANT SELECT, INSERT ON customer_merge_items TO draqen_app;
REVOKE DELETE ON customer_merges FROM draqen_app;
REVOKE UPDATE, DELETE ON customer_merge_items FROM draqen_app;
