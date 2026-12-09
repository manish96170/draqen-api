-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, step 12). access_requests, elevations, view_as_sessions, access_reviews and issue_shares (data-model 01 sections 3.23 to 3.27).
-- access_review_items and invitation_shares are F02-02 and are not created here. issue_shares.issue_id and customer_id, view_as_sessions.target_customer_id have
-- no foreign key yet: issues is F04-U50 and customers is F14-44, which add them in their own modules (design note option b; issue_shares.issue_id is
-- ON DELETE CASCADE in the model). elevations.assignment_id and access_requests.requested_role_id have no foreign key in docs ddl 01 and none here.
-- Triggers: access requests and elevations are for internal members only, nobody approves their own elevation, issue shares go to guest or customer members,
-- scope targets are checked by identity.scope_target_check (elevations). The elevation approval checks of step 18 are CHECK constraints of the table.
-- issue_shares.created_by_id is a composite foreign key to workspace_members as the 3.27 table says (docs ddl 01 lists it as a plain user reference: open question).
-- +goose Up

CREATE TABLE access_requests (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  requester_user_id uuid NOT NULL,
  resource_type text NOT NULL CHECK (resource_type IN ('team', 'project', 'issue', 'customer', 'page', 'role')),
  resource_id uuid,
  resource_key text,
  permission text,
  requested_role_id uuid,
  reason text NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 1000),
  status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'denied', 'canceled', 'expired')),
  decided_by_id uuid REFERENCES users (id),
  decided_at timestamptz,
  decision_note text,
  granted_assignment_id uuid,
  granted_expires_at timestamptz,
  expires_at timestamptz NOT NULL DEFAULT now() + interval '14 days',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, requester_user_id) REFERENCES workspace_members (workspace_id, user_id),
  FOREIGN KEY (workspace_id, granted_assignment_id) REFERENCES role_assignments (workspace_id, id)
);
CREATE UNIQUE INDEX ux_access_requests_pending ON access_requests (workspace_id, requester_user_id, resource_type, coalesce(resource_id, '00000000-0000-0000-0000-000000000000'::uuid), coalesce(resource_key, '')) WHERE status = 'pending';
CREATE INDEX ix_access_requests_queue ON access_requests (workspace_id, status, created_at DESC, id);
CREATE INDEX ix_access_requests_mine ON access_requests (workspace_id, requester_user_id, created_at DESC);
CREATE INDEX ix_access_requests_resource ON access_requests (workspace_id, resource_type, resource_id) WHERE status = 'pending';
CREATE INDEX ix_access_requests_expiry ON access_requests (expires_at) WHERE status = 'pending';
CREATE INDEX ix_access_requests_granted_assignment_id ON access_requests (workspace_id, granted_assignment_id) WHERE granted_assignment_id IS NOT NULL;

CREATE TABLE elevations (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  user_id uuid NOT NULL,
  role_id uuid NOT NULL,
  scope_type text NOT NULL DEFAULT 'workspace' CHECK (scope_type IN ('workspace', 'team', 'project', 'issue_type', 'customer', 'label')),
  scope_id uuid,
  reason text NOT NULL,
  requested_at timestamptz NOT NULL DEFAULT now(),
  approved_by_id uuid REFERENCES users (id),
  approved_at timestamptz,
  starts_at timestamptz,
  expires_at timestamptz NOT NULL,
  ended_at timestamptz,
  ended_reason text CHECK (ended_reason IN ('expired', 'revoked')),
  assignment_id uuid,
  status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'active', 'ended', 'denied')),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  FOREIGN KEY (workspace_id, role_id) REFERENCES roles (workspace_id, id),
  CHECK ((scope_type = 'workspace' AND scope_id IS NULL) OR (scope_type IN ('team', 'project', 'issue_type', 'customer', 'label') AND scope_id IS NOT NULL)),
  CHECK (status NOT IN ('active', 'ended') OR approved_by_id IS NOT NULL),
  CHECK (expires_at > requested_at)
);
CREATE UNIQUE INDEX ux_elevations_open ON elevations (workspace_id, user_id, role_id) WHERE status IN ('pending', 'active');
CREATE INDEX ix_elevations_active ON elevations (workspace_id, status, expires_at) WHERE status = 'active';
CREATE INDEX ix_elevations_user ON elevations (workspace_id, user_id, created_at DESC);
CREATE INDEX ix_elevations_pending ON elevations (workspace_id, status) WHERE status = 'pending';
CREATE INDEX ix_elevations_role_id ON elevations (workspace_id, role_id);

CREATE TABLE view_as_sessions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  admin_user_id uuid NOT NULL,
  target_kind text NOT NULL CHECK (target_kind IN ('user', 'role')),
  target_user_id uuid REFERENCES users (id),
  target_role_id uuid,
  target_customer_id uuid,
  target_member_type text NOT NULL CHECK (target_member_type IN ('internal', 'customer', 'guest')),
  reason text,
  started_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  ended_at timestamptz,
  blocked_write_count int NOT NULL DEFAULT 0 CHECK (blocked_write_count >= 0),
  jti text NOT NULL,
  ip inet,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (jti),
  FOREIGN KEY (workspace_id, admin_user_id) REFERENCES workspace_members (workspace_id, user_id),
  FOREIGN KEY (workspace_id, target_role_id) REFERENCES roles (workspace_id, id),
  CHECK ((target_kind = 'user' AND target_user_id IS NOT NULL AND target_role_id IS NULL) OR (target_kind = 'role' AND target_role_id IS NOT NULL AND target_user_id IS NULL)),
  CHECK (target_customer_id IS NULL OR target_kind = 'role')
);
CREATE INDEX ix_view_as_admin ON view_as_sessions (workspace_id, admin_user_id, started_at DESC);
CREATE INDEX ix_view_as_target ON view_as_sessions (workspace_id, target_user_id, started_at DESC) WHERE target_user_id IS NOT NULL;
CREATE INDEX ix_view_as_open ON view_as_sessions (expires_at) WHERE ended_at IS NULL;
CREATE INDEX ix_view_as_sessions_target_role_id ON view_as_sessions (workspace_id, target_role_id) WHERE target_role_id IS NOT NULL;
CREATE INDEX ix_view_as_sessions_target_customer_id ON view_as_sessions (workspace_id, target_customer_id) WHERE target_customer_id IS NOT NULL;

CREATE TABLE access_reviews (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  status text NOT NULL DEFAULT 'generated' CHECK (status IN ('generating', 'generated', 'signed_off', 'canceled')),
  trigger text NOT NULL DEFAULT 'scheduled' CHECK (trigger IN ('scheduled', 'manual')),
  period_start timestamptz NOT NULL,
  period_end timestamptz NOT NULL,
  summary jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(summary) = 'object'),
  report_file_id uuid,
  reviewer_user_id uuid REFERENCES users (id),
  signed_off_at timestamptz,
  reviewer_note text,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id)
);
CREATE INDEX ix_access_reviews_list ON access_reviews (workspace_id, created_at DESC, id);

CREATE TABLE issue_shares (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  issue_id uuid NOT NULL,
  user_id uuid,
  customer_id uuid,
  level text NOT NULL DEFAULT 'view' CHECK (level IN ('view', 'comment', 'edit')),
  expires_at timestamptz,
  note text CHECK (char_length(note) <= 500),
  created_by_id uuid NOT NULL,
  revoked_at timestamptz,
  revoked_by_id uuid REFERENCES users (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  FOREIGN KEY (workspace_id, created_by_id) REFERENCES workspace_members (workspace_id, user_id),
  CHECK (num_nonnulls(user_id, customer_id) = 1)
);
CREATE UNIQUE INDEX ux_issue_shares_user ON issue_shares (issue_id, user_id) WHERE user_id IS NOT NULL AND revoked_at IS NULL;
CREATE UNIQUE INDEX ux_issue_shares_customer ON issue_shares (issue_id, customer_id) WHERE customer_id IS NOT NULL AND revoked_at IS NULL;
CREATE INDEX ix_issue_shares_issue ON issue_shares (workspace_id, issue_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_issue_shares_grantee_user ON issue_shares (workspace_id, user_id, issue_id) WHERE user_id IS NOT NULL AND revoked_at IS NULL;
CREATE INDEX ix_issue_shares_grantee_customer ON issue_shares (workspace_id, customer_id, issue_id) WHERE customer_id IS NOT NULL AND revoked_at IS NULL;
CREATE INDEX ix_issue_shares_expiry ON issue_shares (expires_at) WHERE expires_at IS NOT NULL AND revoked_at IS NULL;

CREATE FUNCTION identity.member_is_internal() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
DECLARE
  uid uuid;
BEGIN
  IF TG_TABLE_NAME = 'access_requests' THEN
    uid := NEW.requester_user_id;
  ELSE
    uid := NEW.user_id;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM public.workspace_members m WHERE m.workspace_id = NEW.workspace_id AND m.user_id = uid AND m.member_type = 'internal') THEN
    RAISE EXCEPTION '% rows are for internal members only', TG_TABLE_NAME USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.elevation_no_self_approval() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NEW.approved_by_id = NEW.user_id THEN
    RAISE EXCEPTION 'nobody approves their own elevation' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.share_grantee_external() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NEW.user_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM public.workspace_members m WHERE m.workspace_id = NEW.workspace_id AND m.user_id = NEW.user_id
      AND m.member_type IN ('guest', 'customer')) THEN
    RAISE EXCEPTION 'an issue share goes to a guest or customer member' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

REVOKE ALL ON FUNCTION identity.member_is_internal(), identity.elevation_no_self_approval(), identity.share_grantee_external() FROM PUBLIC;
CREATE TRIGGER trg_access_request_internal AFTER INSERT OR UPDATE OF requester_user_id ON access_requests FOR EACH ROW EXECUTE FUNCTION identity.member_is_internal();
CREATE TRIGGER trg_elevation_internal AFTER INSERT OR UPDATE OF user_id ON elevations FOR EACH ROW EXECUTE FUNCTION identity.member_is_internal();
CREATE TRIGGER trg_elevation_no_self_approval BEFORE INSERT OR UPDATE OF approved_by_id ON elevations FOR EACH ROW EXECUTE FUNCTION identity.elevation_no_self_approval();
CREATE TRIGGER trg_elevation_scope_target AFTER INSERT OR UPDATE OF scope_type, scope_id ON elevations FOR EACH ROW EXECUTE FUNCTION identity.scope_target_check();
CREATE TRIGGER trg_share_grantee_external AFTER INSERT OR UPDATE OF user_id ON issue_shares FOR EACH ROW EXECUTE FUNCTION identity.share_grantee_external();

REVOKE ALL ON access_requests, elevations, view_as_sessions, access_reviews, issue_shares FROM PUBLIC;
ALTER TABLE access_requests ENABLE ROW LEVEL SECURITY;
ALTER TABLE access_requests FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON access_requests USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON access_requests FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
ALTER TABLE elevations ENABLE ROW LEVEL SECURITY;
ALTER TABLE elevations FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON elevations USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON elevations FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
ALTER TABLE view_as_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE view_as_sessions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON view_as_sessions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE access_reviews ENABLE ROW LEVEL SECURITY;
ALTER TABLE access_reviews FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON access_reviews USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON access_reviews FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
ALTER TABLE issue_shares ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_shares FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_shares USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON issue_shares FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
GRANT SELECT (id, workspace_id, requester_user_id, resource_type, resource_id, resource_key, permission, requested_role_id, reason, status, decided_by_id,
  decided_at, decision_note, granted_assignment_id, granted_expires_at, expires_at, created_at, updated_at) ON access_requests TO draqen_app;
GRANT INSERT (id, workspace_id, requester_user_id, resource_type, resource_id, resource_key, permission, requested_role_id, reason, status, decided_by_id,
  decided_at, decision_note, granted_assignment_id, granted_expires_at, expires_at, created_at, updated_at) ON access_requests TO draqen_app;
GRANT UPDATE (id, workspace_id, requester_user_id, resource_type, resource_id, resource_key, permission, requested_role_id, reason, status, decided_by_id,
  decided_at, decision_note, granted_assignment_id, granted_expires_at, expires_at, created_at, updated_at) ON access_requests TO draqen_app;
GRANT DELETE ON access_requests TO draqen_app;
GRANT SELECT (id, workspace_id, user_id, role_id, scope_type, scope_id, reason, requested_at, approved_by_id, approved_at, starts_at, expires_at, ended_at,
  ended_reason, assignment_id, status, created_at, updated_at) ON elevations TO draqen_app;
GRANT INSERT (id, workspace_id, user_id, role_id, scope_type, scope_id, reason, requested_at, approved_by_id, approved_at, starts_at, expires_at, ended_at,
  ended_reason, assignment_id, status, created_at, updated_at) ON elevations TO draqen_app;
GRANT UPDATE (id, workspace_id, user_id, role_id, scope_type, scope_id, reason, requested_at, approved_by_id, approved_at, starts_at, expires_at, ended_at,
  ended_reason, assignment_id, status, created_at, updated_at) ON elevations TO draqen_app;
GRANT DELETE ON elevations TO draqen_app;
GRANT SELECT (id, workspace_id, admin_user_id, target_kind, target_user_id, target_role_id, target_customer_id, target_member_type, reason, started_at,
  expires_at, ended_at, blocked_write_count, jti, ip, created_at) ON view_as_sessions TO draqen_app;
GRANT INSERT (id, workspace_id, admin_user_id, target_kind, target_user_id, target_role_id, target_customer_id, target_member_type, reason, started_at,
  expires_at, ended_at, blocked_write_count, jti, ip, created_at) ON view_as_sessions TO draqen_app;
GRANT UPDATE (id, workspace_id, admin_user_id, target_kind, target_user_id, target_role_id, target_customer_id, target_member_type, reason, started_at,
  expires_at, ended_at, blocked_write_count, jti, ip, created_at) ON view_as_sessions TO draqen_app;
GRANT DELETE ON view_as_sessions TO draqen_app;
GRANT SELECT (id, workspace_id, status, trigger, period_start, period_end, summary, report_file_id, reviewer_user_id, signed_off_at, reviewer_note,
  created_at, updated_at) ON access_reviews TO draqen_app;
GRANT INSERT (id, workspace_id, status, trigger, period_start, period_end, summary, report_file_id, reviewer_user_id, signed_off_at, reviewer_note,
  created_at, updated_at) ON access_reviews TO draqen_app;
GRANT UPDATE (id, workspace_id, status, trigger, period_start, period_end, summary, report_file_id, reviewer_user_id, signed_off_at, reviewer_note,
  created_at, updated_at) ON access_reviews TO draqen_app;
GRANT DELETE ON access_reviews TO draqen_app;
GRANT SELECT (id, workspace_id, issue_id, user_id, customer_id, level, expires_at, note, created_by_id, revoked_at, revoked_by_id, created_at, updated_at) ON issue_shares TO draqen_app;
GRANT INSERT (id, workspace_id, issue_id, user_id, customer_id, level, expires_at, note, created_by_id, revoked_at, revoked_by_id, created_at, updated_at) ON issue_shares TO draqen_app;
GRANT UPDATE (id, workspace_id, issue_id, user_id, customer_id, level, expires_at, note, created_by_id, revoked_at, revoked_by_id, created_at, updated_at) ON issue_shares TO draqen_app;
GRANT DELETE ON issue_shares TO draqen_app;
