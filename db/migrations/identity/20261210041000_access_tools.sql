-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, data-model 01 section 9 step 12). access_requests (3.23), elevations (3.24), view_as_sessions (3.25), access_reviews (3.26) and issue_shares (3.27).
-- access_review_items and invitation_shares are F02-02 and are not created here.
-- Not created here (modules that run later add each constraint NOT VALID, then VALIDATE): issue_shares.issue_id -> issues, issue_shares.customer_id,
-- view_as_sessions.target_customer_id -> customers. Not created by design: foreign keys of the polymorphic columns (access_requests.resource_id, elevations.scope_id) and of
-- requested_role_id and elevations.assignment_id (the DDL of the data model has none).
-- Decision of this unit (OPEN in the PR): view_as_sessions.admin_user_id and issue_shares.created_by_id are user ids, so their composite foreign keys point at
-- workspace_members (workspace_id, user_id), like every other user reference of a tenant table; the generated schema.json shows the member row id instead.
-- Triggers: only internal members file access requests or take elevations (3.23, 3.24); nobody approves an own elevation (D-perm-11); an issue share goes to a guest or
-- customer member only (3.27).
-- Grants: draqen_app reads, creates, edits and purges these rows under RLS.
-- +goose Up
CREATE TABLE access_requests (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  requester_user_id uuid NOT NULL,
  resource_type text NOT NULL,
  resource_id uuid,
  resource_key text,
  permission text,
  requested_role_id uuid,
  reason text NOT NULL,
  status text NOT NULL DEFAULT 'pending',
  decided_by_id uuid,
  decided_at timestamptz,
  decision_note text,
  granted_assignment_id uuid,
  granted_expires_at timestamptz,
  expires_at timestamptz NOT NULL DEFAULT now() + interval '14 days',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, requester_user_id) REFERENCES workspace_members (workspace_id, user_id),
  FOREIGN KEY (workspace_id, granted_assignment_id) REFERENCES role_assignments (workspace_id, id),
  CONSTRAINT fk_access_requests_decided_by_id FOREIGN KEY (decided_by_id) REFERENCES users (id),
  CHECK (resource_type IN ('team', 'project', 'issue', 'customer', 'page', 'role')),
  CHECK (status IN ('pending', 'approved', 'denied', 'canceled', 'expired')),
  CHECK (char_length(reason) BETWEEN 1 AND 1000)
);
CREATE UNIQUE INDEX ux_access_requests_pending ON access_requests (workspace_id, requester_user_id, resource_type, coalesce(resource_id, '00000000-0000-0000-0000-000000000000'::uuid), coalesce(resource_key, '')) WHERE status = 'pending';
CREATE INDEX ix_access_requests_queue ON access_requests (workspace_id, status, created_at DESC, id);
CREATE INDEX ix_access_requests_mine ON access_requests (workspace_id, requester_user_id, created_at DESC);
CREATE INDEX ix_access_requests_routing ON access_requests (workspace_id, resource_type, resource_id) WHERE status = 'pending';
CREATE INDEX ix_access_requests_expiry ON access_requests (expires_at) WHERE status = 'pending';
CREATE INDEX ix_access_requests_granted_assignment_id ON access_requests (workspace_id, granted_assignment_id) WHERE granted_assignment_id IS NOT NULL;

CREATE TABLE elevations (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  user_id uuid NOT NULL,
  role_id uuid NOT NULL,
  scope_type text NOT NULL DEFAULT 'workspace',
  scope_id uuid,
  reason text NOT NULL,
  requested_at timestamptz NOT NULL DEFAULT now(),
  approved_by_id uuid,
  approved_at timestamptz,
  starts_at timestamptz,
  expires_at timestamptz NOT NULL,
  ended_at timestamptz,
  ended_reason text,
  assignment_id uuid,
  status text NOT NULL DEFAULT 'pending',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  FOREIGN KEY (workspace_id, role_id) REFERENCES roles (workspace_id, id),
  CONSTRAINT fk_elevations_approved_by_id FOREIGN KEY (approved_by_id) REFERENCES users (id),
  CHECK ((scope_type = 'workspace' AND scope_id IS NULL) OR (scope_type IN ('team', 'project', 'issue_type', 'customer', 'label') AND scope_id IS NOT NULL)),
  CHECK (status IN ('pending', 'active', 'ended', 'denied')),
  CHECK (status NOT IN ('active', 'ended') OR approved_by_id IS NOT NULL),
  CHECK (expires_at > requested_at),
  CHECK (ended_reason IS NULL OR ended_reason IN ('expired', 'revoked'))
);
CREATE UNIQUE INDEX ux_elevations_live ON elevations (workspace_id, user_id, role_id) WHERE status IN ('pending', 'active');
CREATE INDEX ix_elevations_active ON elevations (workspace_id, status, expires_at) WHERE status = 'active';
CREATE INDEX ix_elevations_user ON elevations (workspace_id, user_id, created_at DESC);
CREATE INDEX ix_elevations_pending ON elevations (workspace_id, status) WHERE status = 'pending';
CREATE INDEX ix_elevations_role_id ON elevations (workspace_id, role_id);

CREATE TABLE view_as_sessions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  admin_user_id uuid NOT NULL,
  target_kind text NOT NULL,
  target_user_id uuid,
  target_role_id uuid,
  target_customer_id uuid,
  target_member_type text NOT NULL,
  reason text,
  started_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  ended_at timestamptz,
  blocked_write_count int NOT NULL DEFAULT 0,
  jti text NOT NULL,
  ip inet,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (jti),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, admin_user_id) REFERENCES workspace_members (workspace_id, user_id),
  FOREIGN KEY (workspace_id, target_role_id) REFERENCES roles (workspace_id, id),
  CONSTRAINT fk_view_as_sessions_target_user_id FOREIGN KEY (target_user_id) REFERENCES users (id),
  CHECK ((target_kind = 'user' AND target_user_id IS NOT NULL AND target_role_id IS NULL) OR (target_kind = 'role' AND target_role_id IS NOT NULL AND target_user_id IS NULL)),
  CHECK (target_customer_id IS NULL OR target_kind = 'role'),
  CHECK (target_member_type IN ('internal', 'customer', 'guest')),
  CHECK (blocked_write_count >= 0)
);
CREATE INDEX ix_view_as_sessions_admin ON view_as_sessions (workspace_id, admin_user_id, started_at DESC);
CREATE INDEX ix_view_as_sessions_target ON view_as_sessions (workspace_id, target_user_id, started_at DESC) WHERE target_user_id IS NOT NULL;
CREATE INDEX ix_view_as_sessions_open ON view_as_sessions (expires_at) WHERE ended_at IS NULL;
CREATE INDEX ix_view_as_sessions_target_customer_id ON view_as_sessions (workspace_id, target_customer_id) WHERE target_customer_id IS NOT NULL;
CREATE INDEX ix_view_as_sessions_target_role_id ON view_as_sessions (workspace_id, target_role_id) WHERE target_role_id IS NOT NULL;

CREATE TABLE access_reviews (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  status text NOT NULL DEFAULT 'generated',
  trigger text NOT NULL DEFAULT 'scheduled',
  period_start timestamptz NOT NULL,
  period_end timestamptz NOT NULL,
  summary jsonb NOT NULL DEFAULT '{}',
  report_file_id uuid,
  reviewer_user_id uuid,
  signed_off_at timestamptz,
  reviewer_note text,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_access_reviews_reviewer_user_id FOREIGN KEY (reviewer_user_id) REFERENCES users (id),
  CHECK (status IN ('generating', 'generated', 'signed_off', 'canceled')),
  CHECK (trigger IN ('scheduled', 'manual')),
  CHECK (period_end >= period_start)
);
CREATE INDEX ix_access_reviews_list ON access_reviews (workspace_id, created_at DESC, id);

CREATE TABLE issue_shares (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  user_id uuid,
  customer_id uuid,
  level text NOT NULL DEFAULT 'view',
  expires_at timestamptz,
  note text,
  created_by_id uuid NOT NULL,
  revoked_at timestamptz,
  revoked_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  FOREIGN KEY (workspace_id, created_by_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_issue_shares_revoked_by_id FOREIGN KEY (revoked_by_id) REFERENCES users (id),
  CHECK (num_nonnulls(user_id, customer_id) = 1),
  CHECK (level IN ('view', 'comment', 'edit')),
  CHECK (note IS NULL OR char_length(note) <= 500)
);
CREATE UNIQUE INDEX ux_issue_shares_user ON issue_shares (issue_id, user_id) WHERE user_id IS NOT NULL AND revoked_at IS NULL;
CREATE UNIQUE INDEX ux_issue_shares_customer ON issue_shares (issue_id, customer_id) WHERE customer_id IS NOT NULL AND revoked_at IS NULL;
CREATE INDEX ix_issue_shares_issue ON issue_shares (workspace_id, issue_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_issue_shares_grantee_user ON issue_shares (workspace_id, user_id, issue_id) WHERE user_id IS NOT NULL AND revoked_at IS NULL;
CREATE INDEX ix_issue_shares_grantee_customer ON issue_shares (workspace_id, customer_id, issue_id) WHERE customer_id IS NOT NULL AND revoked_at IS NULL;
CREATE INDEX ix_issue_shares_expiry ON issue_shares (expires_at) WHERE expires_at IS NOT NULL AND revoked_at IS NULL;
CREATE INDEX ix_issue_shares_customer_id ON issue_shares (workspace_id, customer_id) WHERE customer_id IS NOT NULL;
CREATE INDEX ix_issue_shares_user_id ON issue_shares (workspace_id, user_id) WHERE user_id IS NOT NULL;

ALTER TABLE access_requests ENABLE ROW LEVEL SECURITY;
ALTER TABLE access_requests FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON access_requests USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE elevations ENABLE ROW LEVEL SECURITY;
ALTER TABLE elevations FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON elevations USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE view_as_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE view_as_sessions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON view_as_sessions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE access_reviews ENABLE ROW LEVEL SECURITY;
ALTER TABLE access_reviews FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON access_reviews USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE issue_shares ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_shares FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_shares USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON access_requests FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON elevations FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON access_reviews FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON issue_shares FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE FUNCTION identity.trg_internal_member() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NEW.workspace_id IS NULL THEN
    RETURN NEW;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM public.workspace_members m WHERE m.workspace_id = NEW.workspace_id AND m.user_id = (to_jsonb(NEW) ->> TG_ARGV[0])::uuid AND m.member_type = 'internal') THEN
    RAISE EXCEPTION '% needs an internal member', TG_TABLE_NAME USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_access_request_internal BEFORE INSERT OR UPDATE OF requester_user_id ON access_requests FOR EACH ROW EXECUTE FUNCTION identity.trg_internal_member('requester_user_id');
CREATE TRIGGER trg_elevation_internal BEFORE INSERT OR UPDATE OF user_id ON elevations FOR EACH ROW EXECUTE FUNCTION identity.trg_internal_member('user_id');

CREATE FUNCTION identity.trg_elevation_no_self_approval() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NEW.approved_by_id = NEW.user_id THEN
    RAISE EXCEPTION 'nobody approves an own elevation' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_elevation_no_self_approval BEFORE INSERT OR UPDATE OF approved_by_id, user_id ON elevations FOR EACH ROW EXECUTE FUNCTION identity.trg_elevation_no_self_approval();

CREATE FUNCTION identity.trg_share_grantee_external() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NEW.workspace_id IS NULL THEN
    RETURN NEW;
  END IF;
  IF NEW.user_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM public.workspace_members m WHERE m.workspace_id = NEW.workspace_id AND m.user_id = NEW.user_id AND m.member_type IN ('guest', 'customer')) THEN
    RAISE EXCEPTION 'an issue share goes to a guest or customer member' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_share_grantee_external BEFORE INSERT OR UPDATE OF user_id ON issue_shares FOR EACH ROW EXECUTE FUNCTION identity.trg_share_grantee_external();

REVOKE ALL ON access_requests, elevations, view_as_sessions, access_reviews, issue_shares FROM PUBLIC;
REVOKE ALL ON FUNCTION identity.trg_internal_member(), identity.trg_elevation_no_self_approval(), identity.trg_share_grantee_external() FROM PUBLIC;
GRANT SELECT ON access_requests TO draqen_app;
GRANT INSERT ON access_requests TO draqen_app;
GRANT UPDATE (resource_key, permission, requested_role_id, reason, status, decided_by_id, decided_at, decision_note, granted_assignment_id, granted_expires_at, expires_at, updated_at) ON access_requests TO draqen_app;
GRANT DELETE ON access_requests TO draqen_app;
GRANT SELECT ON elevations TO draqen_app;
GRANT INSERT ON elevations TO draqen_app;
GRANT UPDATE (reason, approved_by_id, approved_at, starts_at, expires_at, ended_at, ended_reason, assignment_id, status, updated_at) ON elevations TO draqen_app;
GRANT DELETE ON elevations TO draqen_app;
GRANT SELECT ON view_as_sessions TO draqen_app;
GRANT INSERT ON view_as_sessions TO draqen_app;
GRANT UPDATE (ended_at, blocked_write_count) ON view_as_sessions TO draqen_app;
GRANT DELETE ON view_as_sessions TO draqen_app;
GRANT SELECT ON access_reviews TO draqen_app;
GRANT INSERT ON access_reviews TO draqen_app;
GRANT UPDATE (status, summary, report_file_id, reviewer_user_id, signed_off_at, reviewer_note, updated_at) ON access_reviews TO draqen_app;
GRANT DELETE ON access_reviews TO draqen_app;
GRANT SELECT ON issue_shares TO draqen_app;
GRANT INSERT ON issue_shares TO draqen_app;
GRANT UPDATE (level, expires_at, note, revoked_at, revoked_by_id, updated_at) ON issue_shares TO draqen_app;
GRANT DELETE ON issue_shares TO draqen_app;
