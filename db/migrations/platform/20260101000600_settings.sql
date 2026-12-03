-- +module: platform
-- +phase: expand
-- Owner: F00 (U96). The two tables of the settings framework as data-model 03 3.29 and 3.30 define them, so settings.Load can upsert the registry and
-- settings.Resolve and Set can read and write overrides (U20). Additive: nothing existing is altered.
-- setting_defs is the INSTANCE registry mirror: no workspace_id, no RLS, no tenant write (the keys come from code, never from a tenant).
-- settings is a tenant table: RLS (ENABLE and FORCE) with the DEC-1 policy and UNIQUE (workspace_id, id). The scope target (team, role, user) is a
-- polymorphic id (data-model 03 3.30 wants it validated by trigger: team or role in the workspace, user a member). Those tables (teams, roles, users,
-- members) do not exist in this tree yet and are owned by other units, so the guard refuses every non-workspace scope (SQLSTATE 0A000) instead of
-- accepting an unchecked target. DEFERRED, proposal awaiting owner: the card's acceptance for team, project, role and user overrides moves to the owner of
-- those tables. Follow-up (merge gate before any non-workspace write is enabled): in the same change that creates the target tables, replace settings_guard()
-- with the 3.30 validation (team or role belongs to the workspace, user is a workspace member, project belongs to it), lift the 0A000 refusal, and add
-- real-role tests with valid, missing and foreign targets per scope. Never lift the refusal without the validation.
-- Scope validity, the lock rule and the value type class are rechecked by an invoker trigger against setting_defs (03 3.30); the trigger function is
-- not SECURITY DEFINER, it runs as the writer, who may read setting_defs.
-- Grants: the exact list is the grant block at the end of this file (and the PR table); nothing is granted to PUBLIC.
-- +goose Up

CREATE TABLE setting_defs (
  key text PRIMARY KEY CHECK (key ~ '^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$'),
  category text NOT NULL CHECK (category ~ '^[a-z][a-z0-9_]*$'),
  value_type text NOT NULL CHECK (value_type IN ('bool', 'int', 'string', 'enum', 'json', 'uuid_ref')),
  json_schema jsonb NOT NULL,
  default_value jsonb NOT NULL,
  scopes text[] NOT NULL CHECK (cardinality(scopes) > 0 AND scopes <@ ARRAY['workspace', 'team', 'project', 'role', 'user']::text[]),
  inherit_group text CHECK (inherit_group IN ('workflow', 'cycles', 'labels', 'templates', 'sla')),
  lockable boolean NOT NULL DEFAULT true,
  writer text NOT NULL DEFAULT 'workspace_admin' CHECK (writer IN ('workspace_admin', 'instance_admin')),
  affects_authz boolean NOT NULL DEFAULT false,
  min_plan text CHECK (min_plan IN ('Free', 'Pro', 'Plus', 'Enterprise')),
  feature_key text,
  is_sensitive boolean NOT NULL DEFAULT false,
  instance_max jsonb,
  since_version text,
  deprecated_at timestamptz
);
CREATE INDEX ix_setting_defs_category ON setting_defs (category);

CREATE TABLE settings (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  scope_type text NOT NULL CHECK (scope_type IN ('workspace', 'team', 'project', 'role', 'user')),
  scope_id uuid NOT NULL,
  key text NOT NULL REFERENCES setting_defs (key),
  value jsonb NOT NULL,
  is_locked boolean NOT NULL DEFAULT false,
  locked_by_id uuid,
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  updated_by_id uuid,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, scope_type, scope_id, key),
  CHECK (scope_type <> 'workspace' OR scope_id = workspace_id)
);
CREATE INDEX ix_settings_scope ON settings (workspace_id, scope_type, scope_id);
CREATE INDEX ix_settings_key ON settings (workspace_id, key);

ALTER TABLE settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE settings FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON settings USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE FUNCTION settings_guard() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
DECLARE d public.setting_defs%ROWTYPE; t text := jsonb_typeof(NEW.value); ok boolean;
BEGIN
  SELECT * INTO d FROM public.setting_defs WHERE key = NEW.key;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'unknown setting key' USING ERRCODE = '23503';
  END IF;
  IF NOT (NEW.scope_type = ANY (d.scopes)) THEN
    RAISE EXCEPTION 'setting % does not allow scope %', NEW.key, NEW.scope_type USING ERRCODE = '23514';
  END IF;
  IF NEW.scope_type <> 'workspace' THEN
    RAISE EXCEPTION 'scope % has no validated target table yet', NEW.scope_type USING ERRCODE = '0A000';
  END IF;
  IF NEW.is_locked AND NOT d.lockable THEN
    RAISE EXCEPTION 'setting % is not lockable', NEW.key USING ERRCODE = '23514';
  END IF;
  ok := CASE d.value_type
      WHEN 'bool' THEN t = 'boolean'
      WHEN 'int' THEN CASE WHEN t = 'number' THEN (NEW.value #>> '{}')::numeric = trunc((NEW.value #>> '{}')::numeric) ELSE false END
      WHEN 'string' THEN t = 'string'
      WHEN 'enum' THEN t = 'string'
      WHEN 'uuid_ref' THEN t = 'null' OR (t = 'string' AND (NEW.value #>> '{}') ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$')
      ELSE true END;
  IF NOT ok THEN
    RAISE EXCEPTION 'value of setting % is not of type %', NEW.key, d.value_type USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

CREATE TRIGGER settings_guard BEFORE INSERT OR UPDATE OF key, scope_type, value, is_locked ON settings FOR EACH ROW EXECUTE FUNCTION settings_guard();

REVOKE ALL ON setting_defs, settings FROM PUBLIC;
REVOKE ALL ON FUNCTION settings_guard() FROM PUBLIC;

-- tenant reads the registry, never writes it; draqen_system gets nothing (data-model 4.5), see the PR for the F00 8.7 question
GRANT SELECT ON setting_defs TO draqen_app;
-- overrides under RLS; the scope target and the key are the identity of a row and are never updated; DELETE is the reset and DeleteScope
GRANT SELECT, INSERT, DELETE ON settings TO draqen_app;
GRANT UPDATE (value, is_locked, locked_by_id, version, updated_by_id) ON settings TO draqen_app;
