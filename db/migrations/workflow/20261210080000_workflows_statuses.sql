-- +module: workflow
-- +phase: expand
-- Owner: F06 (F06-01, data-model 03 section 12 step 2). workflows (3.1) and statuses (3.2) with their triggers. The foreign keys INTO these tables from earlier modules
-- (teams, config, issues) are in the deferred-FK file of this module. No pauses_sla column on statuses (R3: the SLA pause toggle lives in sla_pause_rules).
-- Constraint decisions: one live default status per workflow is EXCLUDE (workflow_id WITH =) WHERE (is_default AND deleted_at IS NULL), DEFERRABLE INITIALLY DEFERRED, so a publish
-- can swap the default inside one transaction (a partial unique index cannot be deferred). Max 30 live statuses per workflow: trigger workflow.trg_status_cap, serialised on the
-- workflow row (FOR NO KEY UPDATE). is_duplicate_target is generated from system_key. Statuses are never hard deleted: no DELETE grant, an explicit REVOKE DELETE (soft delete through status_deletion_plans; the open item of the config rls-and-grants file). workflow_id of a status never changes, so it is not in the UPDATE list. workflows are archived (archived_at) and never hard deleted by the app role: their statuses cannot be deleted, so a delete could never succeed once a status exists (the workflow.deleted event of a never published workflow needs a privileged path, OPEN item of the PR).
-- RLS (ENABLE, FORCE, canonical ws_isolation) and grants (draqen_app only) are at the end of this file.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS workflow;
REVOKE ALL ON SCHEMA workflow FROM PUBLIC;
GRANT USAGE ON SCHEMA workflow TO draqen_app, draqen_worker;

CREATE TABLE workflows (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  name_i18n jsonb NOT NULL,
  name_default text NOT NULL,
  description_i18n jsonb,
  seed_key text,
  cloned_from_workflow_id uuid,
  published_version int NOT NULL DEFAULT 0,
  version int NOT NULL DEFAULT 1,
  archived_at timestamptz,
  created_by_type text NOT NULL DEFAULT 'user',
  created_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, seed_key),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_workflows_cloned_from FOREIGN KEY (workspace_id, cloned_from_workflow_id) REFERENCES workflows (workspace_id, id),
  CHECK (jsonb_typeof(name_i18n) = 'object'),
  CHECK (description_i18n IS NULL OR jsonb_typeof(description_i18n) = 'object'),
  CHECK (char_length(btrim(name_default)) BETWEEN 1 AND 200),
  CHECK (cloned_from_workflow_id IS DISTINCT FROM id),
  CHECK (published_version >= 0),
  CHECK (created_by_type IN ('user', 'api_key', 'app', 'rule', 'loop', 'integration', 'sync', 'import', 'system', 'share_link'))
);
CREATE UNIQUE INDEX uq_workflows_name ON workflows (workspace_id, lower(name_default)) WHERE archived_at IS NULL;
CREATE INDEX ix_workflows_live ON workflows (workspace_id) WHERE archived_at IS NULL;
CREATE INDEX ix_workflows_cloned_from ON workflows (workspace_id, cloned_from_workflow_id) WHERE cloned_from_workflow_id IS NOT NULL;

CREATE TABLE statuses (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  workflow_id uuid NOT NULL,
  name_i18n jsonb NOT NULL,
  name_default text NOT NULL,
  description_i18n jsonb,
  category text NOT NULL,
  color text NOT NULL DEFAULT '#8A8F98',
  customer_label jsonb,
  system_key text,
  is_default boolean NOT NULL DEFAULT false,
  is_duplicate_target boolean GENERATED ALWAYS AS (coalesce(system_key = 'duplicate', false)) STORED NOT NULL,
  sort_key text COLLATE "C" NOT NULL,
  seed_key text,
  version int NOT NULL DEFAULT 1,
  deleted_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_statuses_workflow_id FOREIGN KEY (workspace_id, workflow_id) REFERENCES workflows (workspace_id, id),
  CONSTRAINT ex_statuses_one_default EXCLUDE USING btree (workflow_id WITH =) WHERE (is_default AND deleted_at IS NULL) DEFERRABLE INITIALLY DEFERRED,
  CHECK (category IN ('triage', 'backlog', 'unstarted', 'started', 'completed', 'canceled')),
  CHECK (color ~ '^#[0-9A-Fa-f]{6}$'),
  CHECK (system_key IS NULL OR system_key IN ('duplicate', 'reopen_target')),
  CHECK (jsonb_typeof(name_i18n) = 'object'),
  CHECK (description_i18n IS NULL OR jsonb_typeof(description_i18n) = 'object'),
  CHECK (customer_label IS NULL OR jsonb_typeof(customer_label) = 'object'),
  CHECK (char_length(btrim(name_default)) BETWEEN 1 AND 200),
  CHECK (NOT is_duplicate_target OR category = 'canceled'),
  CHECK (NOT is_default OR category IN ('triage', 'backlog', 'unstarted'))
);
CREATE UNIQUE INDEX uq_statuses_name ON statuses (workflow_id, lower(name_default)) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX uq_statuses_system_key ON statuses (workflow_id, system_key) WHERE system_key IS NOT NULL AND deleted_at IS NULL;
CREATE UNIQUE INDEX uq_statuses_seed_key ON statuses (workspace_id, seed_key) WHERE seed_key IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX ix_statuses_picker ON statuses (workflow_id, sort_key) WHERE deleted_at IS NULL;
CREATE INDEX ix_statuses_category ON statuses (workspace_id, workflow_id, category) WHERE deleted_at IS NULL;
CREATE INDEX ix_statuses_workflow_id ON statuses (workspace_id, workflow_id);

CREATE FUNCTION workflow.trg_status_cap() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NEW.deleted_at IS NOT NULL THEN
    RETURN NEW;
  END IF;
  IF TG_OP = 'UPDATE' AND OLD.deleted_at IS NULL AND OLD.workflow_id = NEW.workflow_id THEN
    RETURN NEW;
  END IF;
  PERFORM 1 FROM public.workflows w WHERE w.workspace_id = NEW.workspace_id AND w.id = NEW.workflow_id FOR NO KEY UPDATE;
  IF (SELECT count(*) FROM public.statuses s WHERE s.workflow_id = NEW.workflow_id AND s.deleted_at IS NULL AND s.id <> NEW.id) >= 30 THEN
    RAISE EXCEPTION 'a workflow holds at most 30 live statuses' USING ERRCODE = '23514', CONSTRAINT = 'statuses_per_workflow_max';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER statuses_cap BEFORE INSERT OR UPDATE OF workflow_id, deleted_at ON statuses FOR EACH ROW EXECUTE FUNCTION workflow.trg_status_cap();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON workflows FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON statuses FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON FUNCTION workflow.trg_status_cap() FROM PUBLIC;

ALTER TABLE workflows ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflows FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON workflows USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE statuses ENABLE ROW LEVEL SECURITY;
ALTER TABLE statuses FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON statuses USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
REVOKE ALL ON workflows, statuses FROM PUBLIC;
GRANT SELECT, INSERT ON workflows TO draqen_app;
GRANT UPDATE (name_i18n, name_default, description_i18n, seed_key, cloned_from_workflow_id, published_version, version, archived_at, updated_at) ON workflows TO draqen_app;
GRANT SELECT, INSERT ON statuses TO draqen_app;
GRANT UPDATE (name_i18n, name_default, description_i18n, category, color, customer_label, system_key, is_default, sort_key, seed_key, version, deleted_at, updated_at) ON statuses TO draqen_app;
REVOKE DELETE ON statuses FROM draqen_app;
