-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-02, data-model 01 section 3.26.1). access_review_items: per-row evidence and reviewer decisions of an access review; access_reviews.summary stays the roll-up.
-- Cascades with the review (retention = the review's). user_id and decided_by_id are user references (11.3) and point at users, not at workspace_members: an item is evidence of
-- an open review and outlives the membership of the subject. ref_id is polymorphic by kind (assignment, override, elevation or invitation) and has no foreign key.
-- Grants: draqen_app reads, creates, records a decision (decision, decided_by_id, decided_at, decision_note, applied_at) and deletes under RLS; detail is evidence and is never updated.
-- +goose Up
CREATE TABLE access_review_items (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  review_id uuid NOT NULL,
  kind text NOT NULL,
  user_id uuid,
  role_id uuid,
  ref_id uuid,
  detail jsonb NOT NULL,
  decision text,
  decided_by_id uuid,
  decided_at timestamptz,
  decision_note text,
  applied_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, review_id) REFERENCES access_reviews (workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, role_id) REFERENCES roles (workspace_id, id),
  CONSTRAINT fk_access_review_items_user_id FOREIGN KEY (user_id) REFERENCES users (id),
  CONSTRAINT fk_access_review_items_decided_by_id FOREIGN KEY (decided_by_id) REFERENCES users (id),
  CHECK (kind IN ('member', 'inactive_user', 'guest_expiring', 'elevation_active', 'scoped_override', 'admin_or_owner', 'external_no_expiry', 'stale_invitation', 'assignment_expiring')),
  CHECK (decision IS NULL OR decision IN ('keep', 'revoke', 'flag')),
  CHECK ((decision IS NULL) = (decided_at IS NULL)),
  CHECK (jsonb_typeof(detail) = 'object'),
  CHECK (decision_note IS NULL OR char_length(decision_note) <= 500)
);
CREATE INDEX ix_access_review_items_review ON access_review_items (workspace_id, review_id, kind, id);
CREATE INDEX ix_access_review_items_undecided ON access_review_items (workspace_id, review_id) WHERE decision IS NULL;
CREATE INDEX ix_access_review_items_role_id ON access_review_items (workspace_id, role_id) WHERE role_id IS NOT NULL;
CREATE INDEX ix_access_review_items_user_id ON access_review_items (user_id) WHERE user_id IS NOT NULL;
CREATE INDEX ix_access_review_items_decided_by_id ON access_review_items (decided_by_id) WHERE decided_by_id IS NOT NULL;

ALTER TABLE access_review_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE access_review_items FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON access_review_items USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON access_review_items FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON access_review_items FROM PUBLIC;
GRANT SELECT ON access_review_items TO draqen_app;
GRANT INSERT ON access_review_items TO draqen_app;
GRANT UPDATE (decision, decided_by_id, decided_at, decision_note, applied_at, updated_at) ON access_review_items TO draqen_app;
GRANT DELETE ON access_review_items TO draqen_app;
