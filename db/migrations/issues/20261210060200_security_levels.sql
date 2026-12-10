-- +module: issues
-- +phase: expand
-- Owner: F04 (F04-U50, data-model 02 section 11 step 002a, S1). The four tables of 3.28: security_levels, security_level_owners, security_level_members and
-- security_default_rules, with security_levels.no_external_translation (D-F24-5, migration 16). Must precede issues (issues.security_level_id points at security_levels).
-- security_default_rules is created without the projects foreign key (projects belong to a later module; the cross-domain file of module planning adds it).
-- Static subjects are internal only, declaratively: subject_member_type is fixed to 'internal' and the composite foreign keys carry it, so a customer or guest member is
-- refused by the key (dynamic rows have no key columns and the keys are skipped). The exactly-one-subject and exactly-one-scope checks are CHECK constraints.
-- A change of the three membership tables takes effect on the next request through identity.trg_bump_authz_version (the roles epoch, 3.1.2; requested by S1).
-- key is immutable. A level is never hard-deleted once an issue uses it (issues.security_level_id is ON DELETE RESTRICT, next files).
-- Grants (draqen_app only): levels are read, created, edited and deleted (an unused level may be deleted, 3.28.1); owners, members and default rules are read, created and
-- deleted, a default rule may change its level. Columns that identify a row or its creator are never updated.
-- +goose Up
CREATE TABLE security_levels (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  key text NOT NULL,
  name jsonb NOT NULL,
  description text,
  color text NOT NULL DEFAULT '#ef4444',
  icon text NOT NULL DEFAULT 'lock',
  position int NOT NULL DEFAULT 0,
  is_active boolean NOT NULL DEFAULT true,
  archived_at timestamptz,
  created_by_id uuid NOT NULL,
  version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  no_external_translation boolean NOT NULL DEFAULT false,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, key),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_security_levels_created_by_id FOREIGN KEY (workspace_id, created_by_id) REFERENCES workspace_members (workspace_id, user_id),
  CHECK (key ~ '^[a-z][a-z0-9_]{1,31}$'),
  CHECK (jsonb_typeof(name) = 'object'),
  CHECK (char_length(description) <= 2000),
  CHECK (color ~ '^#[0-9a-fA-F]{6}$'),
  CHECK (is_active = (archived_at IS NULL)),
  CHECK (version >= 1)
);
CREATE INDEX ix_security_levels_picker ON security_levels (workspace_id, position) WHERE archived_at IS NULL;
CREATE TRIGGER trg_security_levels_immutable BEFORE UPDATE ON security_levels FOR EACH ROW EXECUTE FUNCTION issues.trg_immutable('key');
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON security_levels FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE security_level_owners (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  level_id uuid NOT NULL,
  subject_type text NOT NULL,
  user_id uuid,
  group_id uuid,
  subject_member_type text NOT NULL DEFAULT 'internal',
  created_by_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_security_level_owners_level_id FOREIGN KEY (workspace_id, level_id) REFERENCES security_levels (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_security_level_owners_user_id FOREIGN KEY (workspace_id, user_id, subject_member_type) REFERENCES workspace_members (workspace_id, user_id, member_type),
  CONSTRAINT fk_security_level_owners_group_id FOREIGN KEY (workspace_id, group_id, subject_member_type) REFERENCES groups (workspace_id, id, member_type),
  CONSTRAINT fk_security_level_owners_created_by_id FOREIGN KEY (workspace_id, created_by_id) REFERENCES workspace_members (workspace_id, user_id),
  CHECK (subject_type IN ('user', 'group')),
  CHECK (subject_member_type = 'internal'),
  CHECK ((subject_type = 'user' AND user_id IS NOT NULL AND group_id IS NULL) OR (subject_type = 'group' AND group_id IS NOT NULL AND user_id IS NULL))
);
CREATE UNIQUE INDEX ux_security_level_owners_user ON security_level_owners (level_id, user_id) WHERE subject_type = 'user';
CREATE UNIQUE INDEX ux_security_level_owners_group ON security_level_owners (level_id, group_id) WHERE subject_type = 'group';
CREATE INDEX ix_security_level_owners_user ON security_level_owners (workspace_id, user_id) WHERE subject_type = 'user';
CREATE INDEX ix_security_level_owners_group ON security_level_owners (workspace_id, group_id) WHERE subject_type = 'group';
CREATE INDEX ix_security_level_owners_level_id ON security_level_owners (workspace_id, level_id);

CREATE TABLE security_level_members (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  level_id uuid NOT NULL,
  subject_type text NOT NULL,
  user_id uuid,
  group_id uuid,
  role_id uuid,
  dynamic_kind text,
  subject_member_type text NOT NULL DEFAULT 'internal',
  added_by_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_security_level_members_level_id FOREIGN KEY (workspace_id, level_id) REFERENCES security_levels (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_security_level_members_user_id FOREIGN KEY (workspace_id, user_id, subject_member_type) REFERENCES workspace_members (workspace_id, user_id, member_type),
  CONSTRAINT fk_security_level_members_group_id FOREIGN KEY (workspace_id, group_id, subject_member_type) REFERENCES groups (workspace_id, id, member_type),
  CONSTRAINT fk_security_level_members_role_id FOREIGN KEY (workspace_id, role_id, subject_member_type) REFERENCES roles (workspace_id, id, member_type),
  CONSTRAINT fk_security_level_members_added_by_id FOREIGN KEY (workspace_id, added_by_id) REFERENCES workspace_members (workspace_id, user_id),
  CHECK (subject_type IN ('user', 'group', 'role', 'dynamic')),
  CHECK (subject_member_type = 'internal'),
  CHECK ((subject_type = 'user' AND user_id IS NOT NULL AND group_id IS NULL AND role_id IS NULL AND dynamic_kind IS NULL)
    OR (subject_type = 'group' AND group_id IS NOT NULL AND user_id IS NULL AND role_id IS NULL AND dynamic_kind IS NULL)
    OR (subject_type = 'role' AND role_id IS NOT NULL AND user_id IS NULL AND group_id IS NULL AND dynamic_kind IS NULL)
    OR (subject_type = 'dynamic' AND dynamic_kind IN ('reporter', 'assignees', 'customer_admins_of_issue_customer') AND user_id IS NULL AND group_id IS NULL AND role_id IS NULL))
);
CREATE UNIQUE INDEX ux_security_level_members_user ON security_level_members (level_id, user_id) WHERE subject_type = 'user';
CREATE UNIQUE INDEX ux_security_level_members_group ON security_level_members (level_id, group_id) WHERE subject_type = 'group';
CREATE UNIQUE INDEX ux_security_level_members_role ON security_level_members (level_id, role_id) WHERE subject_type = 'role';
CREATE UNIQUE INDEX ux_security_level_members_dynamic ON security_level_members (level_id, dynamic_kind) WHERE subject_type = 'dynamic';
CREATE INDEX ix_security_level_members_user ON security_level_members (workspace_id, user_id) WHERE subject_type = 'user';
CREATE INDEX ix_security_level_members_group ON security_level_members (workspace_id, group_id) WHERE subject_type = 'group';
CREATE INDEX ix_security_level_members_role ON security_level_members (workspace_id, role_id) WHERE subject_type = 'role';
CREATE INDEX ix_security_level_members_dynamic ON security_level_members (workspace_id, dynamic_kind) WHERE subject_type = 'dynamic';
CREATE INDEX ix_security_level_members_level_id ON security_level_members (workspace_id, level_id);

CREATE TABLE security_default_rules (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  scope_type text NOT NULL,
  team_id uuid,
  project_id uuid,
  issue_type_id uuid,
  level_id uuid NOT NULL,
  created_by_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_security_default_rules_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_security_default_rules_issue_type_id FOREIGN KEY (workspace_id, issue_type_id) REFERENCES issue_types (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_security_default_rules_level_id FOREIGN KEY (workspace_id, level_id) REFERENCES security_levels (workspace_id, id) ON DELETE RESTRICT,
  CONSTRAINT fk_security_default_rules_created_by_id FOREIGN KEY (workspace_id, created_by_id) REFERENCES workspace_members (workspace_id, user_id),
  CHECK (scope_type IN ('team', 'project', 'issue_type')),
  CHECK ((scope_type = 'team' AND team_id IS NOT NULL AND project_id IS NULL AND issue_type_id IS NULL)
    OR (scope_type = 'project' AND project_id IS NOT NULL AND team_id IS NULL AND issue_type_id IS NULL)
    OR (scope_type = 'issue_type' AND issue_type_id IS NOT NULL AND team_id IS NULL AND project_id IS NULL))
);
CREATE UNIQUE INDEX ux_security_default_rules_team ON security_default_rules (team_id) WHERE scope_type = 'team';
CREATE UNIQUE INDEX ux_security_default_rules_project ON security_default_rules (project_id) WHERE scope_type = 'project';
CREATE UNIQUE INDEX ux_security_default_rules_issue_type ON security_default_rules (issue_type_id) WHERE scope_type = 'issue_type';
CREATE INDEX ix_security_default_rules_team_id ON security_default_rules (workspace_id, team_id) WHERE team_id IS NOT NULL;
CREATE INDEX ix_security_default_rules_project_id ON security_default_rules (workspace_id, project_id) WHERE project_id IS NOT NULL;
CREATE INDEX ix_security_default_rules_issue_type_id ON security_default_rules (workspace_id, issue_type_id) WHERE issue_type_id IS NOT NULL;
CREATE INDEX ix_security_default_rules_level_id ON security_default_rules (workspace_id, level_id);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON security_default_rules FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE CONSTRAINT TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON security_levels DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('roles');
CREATE CONSTRAINT TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON security_level_members DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('roles');
CREATE CONSTRAINT TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON security_level_owners DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('roles');

REVOKE ALL ON security_levels, security_level_owners, security_level_members, security_default_rules FROM PUBLIC;
GRANT SELECT, INSERT, DELETE ON security_levels, security_level_owners, security_level_members, security_default_rules TO draqen_app;
GRANT UPDATE (name, description, color, icon, position, is_active, archived_at, no_external_translation, version, updated_at) ON security_levels TO draqen_app;
GRANT UPDATE (level_id, updated_at) ON security_default_rules TO draqen_app;
