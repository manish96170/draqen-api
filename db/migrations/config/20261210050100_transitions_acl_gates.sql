-- +module: config
-- +phase: expand
-- Owner: F03 (F03-37, data-model 03 section 12 step 3). workflow_transitions (3.3), workflow_transition_acl (3.4) and workflow_gates (3.5).
-- Not created here (module workflow, F06-01, runs after config and adds them NOT VALID, then VALIDATE): the composite foreign keys of workflow_id to workflows and of from_status_id
-- and to_status_id to statuses (design note 5.3). The columns exist; the trigger check_transition_workflow (both statuses belong to workflow_id) is created here and does nothing
-- until public.statuses exists, because a status that does not exist cannot belong to anything.
-- workflow_gates.gate_type references gate_types(key) (F00-U108, platform, which runs first): decision D of the design note.
-- Constraint decisions: the unique (workflow_id, from_status_id, to_status_id) is NULLS NOT DISTINCT and DEFERRABLE INITIALLY DEFERRED (edge replacement inside one publish).
-- An ACL row needs exactly one of role, group, member type, matching subject_type (3.4). workflow_gates.config is a JSON object (3.5); i18n maps are JSON objects (3.0).
-- Grants (draqen_app only): transitions are read, created, edited and hard deleted by a draft publish; ACL rows are read, created and deleted (a publish replaces them);
-- gates are read, created, edited and deleted (gate.deleted is emitted at publish).
-- +goose Up
CREATE TABLE workflow_transitions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  workflow_id uuid NOT NULL,
  from_status_id uuid,
  to_status_id uuid NOT NULL,
  name_i18n jsonb,
  is_enabled boolean NOT NULL DEFAULT true,
  access_mode text NOT NULL DEFAULT 'everyone',
  sort_key text COLLATE "C" NOT NULL,
  version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  CONSTRAINT uq_workflow_transitions_edge UNIQUE NULLS NOT DISTINCT (workflow_id, from_status_id, to_status_id) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (from_status_id IS DISTINCT FROM to_status_id),
  CHECK (access_mode IN ('everyone', 'restricted')),
  CHECK (name_i18n IS NULL OR jsonb_typeof(name_i18n) = 'object')
);
CREATE INDEX ix_workflow_transitions_entry ON workflow_transitions (workflow_id, to_status_id);
CREATE INDEX ix_workflow_transitions_from_status_id ON workflow_transitions (workspace_id, from_status_id) WHERE from_status_id IS NOT NULL;
CREATE INDEX ix_workflow_transitions_to_status_id ON workflow_transitions (workspace_id, to_status_id);

CREATE TABLE workflow_transition_acl (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  transition_id uuid NOT NULL,
  subject_type text NOT NULL,
  role_id uuid,
  group_id uuid,
  member_type text,
  effect text NOT NULL DEFAULT 'allow',
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  CONSTRAINT uq_workflow_transition_acl_subject UNIQUE NULLS NOT DISTINCT (transition_id, subject_type, role_id, group_id, member_type),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_workflow_transition_acl_transition_id FOREIGN KEY (workspace_id, transition_id) REFERENCES workflow_transitions (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_workflow_transition_acl_role_id FOREIGN KEY (workspace_id, role_id) REFERENCES roles (workspace_id, id),
  CONSTRAINT fk_workflow_transition_acl_group_id FOREIGN KEY (workspace_id, group_id) REFERENCES groups (workspace_id, id),
  CHECK (subject_type IN ('role', 'group', 'member_type')),
  CHECK (member_type IS NULL OR member_type IN ('internal', 'customer', 'guest')),
  CHECK (effect IN ('allow', 'deny')),
  CHECK ((subject_type = 'role' AND role_id IS NOT NULL AND group_id IS NULL AND member_type IS NULL)
    OR (subject_type = 'group' AND group_id IS NOT NULL AND role_id IS NULL AND member_type IS NULL)
    OR (subject_type = 'member_type' AND member_type IS NOT NULL AND role_id IS NULL AND group_id IS NULL))
);
CREATE INDEX ix_workflow_transition_acl_transition_id ON workflow_transition_acl (transition_id);
CREATE INDEX ix_workflow_transition_acl_role_id ON workflow_transition_acl (workspace_id, role_id) WHERE role_id IS NOT NULL;
CREATE INDEX ix_workflow_transition_acl_group_id ON workflow_transition_acl (workspace_id, group_id) WHERE group_id IS NOT NULL;

CREATE TABLE workflow_gates (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  workflow_id uuid NOT NULL,
  transition_id uuid NOT NULL,
  gate_type text NOT NULL,
  config jsonb NOT NULL,
  config_schema_version int NOT NULL DEFAULT 1,
  when_filter jsonb,
  message_i18n jsonb,
  position int NOT NULL DEFAULT 0,
  is_enabled boolean NOT NULL DEFAULT true,
  version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_workflow_gates_gate_type FOREIGN KEY (gate_type) REFERENCES gate_types (key),
  CONSTRAINT fk_workflow_gates_transition_id FOREIGN KEY (workspace_id, transition_id) REFERENCES workflow_transitions (workspace_id, id) ON DELETE CASCADE,
  CHECK (jsonb_typeof(config) = 'object'),
  CHECK (message_i18n IS NULL OR jsonb_typeof(message_i18n) = 'object')
);
CREATE INDEX ix_workflow_gates_fetch ON workflow_gates (transition_id, position) WHERE is_enabled;
CREATE INDEX ix_workflow_gates_workflow_id ON workflow_gates (workflow_id);
CREATE INDEX ix_workflow_gates_count ON workflow_gates (workspace_id, workflow_id, is_enabled);

CREATE FUNCTION config.check_transition_workflow() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_bad int;
BEGIN
  IF to_regclass('public.statuses') IS NULL THEN
    RETURN NEW;
  END IF;
  SELECT count(*) INTO v_bad FROM (SELECT NEW.from_status_id AS id WHERE NEW.from_status_id IS NOT NULL UNION ALL SELECT NEW.to_status_id) x
    WHERE NOT EXISTS (SELECT 1 FROM public.statuses s WHERE s.workspace_id = NEW.workspace_id AND s.id = x.id AND s.workflow_id = NEW.workflow_id);
  IF v_bad > 0 THEN
    RAISE EXCEPTION 'both statuses of a transition must belong to its workflow' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER check_transition_workflow BEFORE INSERT OR UPDATE OF workflow_id, from_status_id, to_status_id ON workflow_transitions FOR EACH ROW EXECUTE FUNCTION config.check_transition_workflow();

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON workflow_transitions FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON workflow_gates FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON workflow_transitions, workflow_transition_acl, workflow_gates FROM PUBLIC;
REVOKE ALL ON FUNCTION config.check_transition_workflow() FROM PUBLIC;
GRANT SELECT ON workflow_transitions TO draqen_app;
GRANT INSERT ON workflow_transitions TO draqen_app;
GRANT UPDATE (from_status_id, to_status_id, name_i18n, is_enabled, access_mode, sort_key, version, updated_at) ON workflow_transitions TO draqen_app;
GRANT DELETE ON workflow_transitions TO draqen_app;
GRANT SELECT ON workflow_transition_acl TO draqen_app;
GRANT INSERT ON workflow_transition_acl TO draqen_app;
GRANT DELETE ON workflow_transition_acl TO draqen_app;
GRANT SELECT ON workflow_gates TO draqen_app;
GRANT INSERT ON workflow_gates TO draqen_app;
GRANT UPDATE (gate_type, config, config_schema_version, when_filter, message_i18n, position, is_enabled, version, updated_at) ON workflow_gates TO draqen_app;
GRANT DELETE ON workflow_gates TO draqen_app;
