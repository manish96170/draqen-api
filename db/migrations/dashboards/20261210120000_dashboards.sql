-- +module: dashboards
-- +phase: expand
-- Owner: F23 module (dashboards), written by F10 (F10-92, data-model 04 section 19 step 11). dashboards (11.1), dashboard_widgets (11.2) with the widget_count trigger, dashboard_shares (11.3),
-- dashboard_schedules (11.4), dashboard_schedule_runs (11.4, PARTITION BY RANGE (created_at), monthly) and dashboard_role_templates (11.7). bi_credentials and the schedule and run columns
-- of F23 (step 050a, F23 R-F23-1 and R-F23-3: hidden_state and widgets_total are in the run table from the start) belong to the F23 units; bi_credentials is not created here.
-- The partitioned table follows rule H of the base migrations note (parent, DEFAULT partition with its guards, registry and gate rows; the U67 creator makes the months).
-- Foreign keys: dashboard_schedule_runs.file_id -> files (issues module, earlier). Polymorphic target_id columns have no foreign key by design. Guests and customers read only dashboards
-- with a customer share (restrictive policy, 14.1). Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE (SELECT, INSERT and UPDATE on the run table: runs are never deleted by the app).
-- widget_count trigger: dashboards.widget_count follows the rows of dashboard_widgets (the data model caps it at 30; the workspace setting dashboards.max_widgets is enforced by the service).
-- +goose Up
CREATE TABLE dashboards (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  archived_at timestamptz,
  deleted_at timestamptz,
  version int NOT NULL DEFAULT 1,
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  kind text NOT NULL DEFAULT 'custom' CHECK (kind IN ('builtin', 'custom', 'template')),
  system_key text,
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  description text,
  owner_id uuid,
  scope text NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team', 'workspace')),
  team_id uuid,
  cloned_from_id uuid,
  layout jsonb NOT NULL DEFAULT '{"v":1,"cols":12,"row_height":40}',
  global_filters jsonb NOT NULL DEFAULT '{}',
  refresh_s int NOT NULL DEFAULT 300 CHECK (refresh_s IN (0, 30, 60, 300)),
  widget_count int NOT NULL DEFAULT 0 CHECK (widget_count <= 30),
  is_tv_ready boolean NOT NULL DEFAULT true,
  sort_key text COLLATE "C" NOT NULL,
  search tsvector GENERATED ALWAYS AS (to_tsvector('simple', coalesce(name, '') || ' ' || coalesce(description, ''))) STORED,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK ((scope = 'team') = (team_id IS NOT NULL)),
  CHECK ((kind = 'custom') = (owner_id IS NOT NULL OR scope <> 'personal')),
  CONSTRAINT fk_dashboards_owner_id FOREIGN KEY (workspace_id, owner_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_dashboards_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CONSTRAINT fk_dashboards_cloned_from_id FOREIGN KEY (workspace_id, cloned_from_id) REFERENCES dashboards (workspace_id, id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON dashboards FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_dashboards_system_key ON dashboards (workspace_id, system_key) WHERE system_key IS NOT NULL;
CREATE UNIQUE INDEX ux_dashboards_clone ON dashboards (owner_id, cloned_from_id) WHERE cloned_from_id IS NOT NULL AND kind = 'custom';
CREATE INDEX ix_dashboards_list ON dashboards (workspace_id, scope, kind, sort_key, id) WHERE deleted_at IS NULL;
CREATE INDEX ix_dashboards_mine ON dashboards (workspace_id, owner_id, sort_key, id) WHERE deleted_at IS NULL;
CREATE INDEX ix_dashboards_team ON dashboards (workspace_id, team_id, sort_key) WHERE scope = 'team' AND deleted_at IS NULL;
CREATE INDEX ix_dashboards_search ON dashboards USING gin (search);
CREATE INDEX ix_dashboards_cloned_from_id ON dashboards (workspace_id, cloned_from_id) WHERE cloned_from_id IS NOT NULL;

CREATE TABLE dashboard_widgets (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1,
  dashboard_id uuid NOT NULL,
  type text NOT NULL CHECK (type IN ('distribution', 'trend', 'burndown', 'velocity', 'flow', 'sla', 'filter_list', 'customer', 'time', 'kpi')),
  title text,
  x smallint NOT NULL CHECK (x >= 0 AND x < 12),
  y int NOT NULL CHECK (y >= 0),
  w smallint NOT NULL CHECK (w BETWEEN 1 AND 12),
  h smallint NOT NULL CHECK (h BETWEEN 1 AND 24),
  config jsonb NOT NULL,
  config_schema_version smallint NOT NULL DEFAULT 1,
  cache_ttl_s int NOT NULL DEFAULT 60,
  timeout_ms int NOT NULL DEFAULT 4000,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (x + w <= 12),
  CONSTRAINT fk_dashboard_widgets_dashboard_id FOREIGN KEY (workspace_id, dashboard_id) REFERENCES dashboards (workspace_id, id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON dashboard_widgets FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_dashboard_widgets_load ON dashboard_widgets (workspace_id, dashboard_id, y, x);
CREATE INDEX ix_dashboard_widgets_type ON dashboard_widgets (workspace_id, type);
CREATE FUNCTION planning.trg_dashboard_widget_count() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF TG_OP IN ('INSERT', 'UPDATE') THEN
    UPDATE public.dashboards d SET widget_count = (SELECT count(*) FROM public.dashboard_widgets w WHERE w.workspace_id = NEW.workspace_id AND w.dashboard_id = NEW.dashboard_id)
      WHERE d.workspace_id = NEW.workspace_id AND d.id = NEW.dashboard_id;
  END IF;
  IF TG_OP = 'DELETE' OR (TG_OP = 'UPDATE' AND OLD.dashboard_id IS DISTINCT FROM NEW.dashboard_id) THEN
    UPDATE public.dashboards d SET widget_count = (SELECT count(*) FROM public.dashboard_widgets w WHERE w.workspace_id = OLD.workspace_id AND w.dashboard_id = OLD.dashboard_id)
      WHERE d.workspace_id = OLD.workspace_id AND d.id = OLD.dashboard_id;
  END IF;
  RETURN NULL;
END
$f$;
REVOKE ALL ON FUNCTION planning.trg_dashboard_widget_count() FROM PUBLIC;
CREATE TRIGGER dashboard_widget_count AFTER INSERT OR UPDATE OF dashboard_id OR DELETE ON dashboard_widgets FOR EACH ROW EXECUTE FUNCTION planning.trg_dashboard_widget_count();

CREATE TABLE dashboard_shares (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  dashboard_id uuid NOT NULL,
  target_type text NOT NULL CHECK (target_type IN ('user', 'group', 'role', 'team', 'workspace', 'customer')),
  target_id uuid,
  permission text NOT NULL DEFAULT 'view' CHECK (permission IN ('view', 'edit')),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (target_type <> 'customer' OR permission = 'view'),
  CONSTRAINT fk_dashboard_shares_dashboard_id FOREIGN KEY (workspace_id, dashboard_id) REFERENCES dashboards (workspace_id, id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON dashboard_shares FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_dashboard_shares_target ON dashboard_shares (dashboard_id, target_type, coalesce(target_id, '00000000-0000-0000-0000-000000000000'::uuid));
CREATE INDEX ix_dashboard_shares_target ON dashboard_shares (workspace_id, target_type, target_id, dashboard_id);

CREATE TABLE dashboard_schedules (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  archived_at timestamptz,
  deleted_at timestamptz,
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  dashboard_id uuid NOT NULL,
  name text,
  cron text NOT NULL,
  timezone text NOT NULL,
  format text NOT NULL CHECK (format IN ('png', 'pdf', 'csv')),
  recipients jsonb NOT NULL,
  widget_ids uuid[],
  global_filters jsonb NOT NULL DEFAULT '{}',
  run_as_user_id uuid NOT NULL,
  is_enabled boolean NOT NULL DEFAULT true,
  next_run_at timestamptz NOT NULL,
  last_run_at timestamptz,
  lang text,
  consecutive_failures int NOT NULL DEFAULT 0,
  last_status text,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_dashboard_schedules_dashboard_id FOREIGN KEY (workspace_id, dashboard_id) REFERENCES dashboards (workspace_id, id),
  CONSTRAINT fk_dashboard_schedules_run_as_user_id FOREIGN KEY (workspace_id, run_as_user_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON dashboard_schedules FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_dashboard_schedules_due ON dashboard_schedules (next_run_at) WHERE is_enabled AND deleted_at IS NULL;
CREATE INDEX ix_dashboard_schedules_dashboard ON dashboard_schedules (workspace_id, dashboard_id);
CREATE INDEX ix_dashboard_schedules_run_as_user_id ON dashboard_schedules (workspace_id, run_as_user_id);

CREATE TABLE dashboard_schedule_runs (
  id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  workspace_id uuid NOT NULL,
  schedule_id uuid NOT NULL,
  status text NOT NULL CHECK (status IN ('queued', 'rendering', 'sent', 'failed', 'skipped')),
  file_id uuid,
  error text,
  duration_ms int,
  scheduled_for timestamptz NOT NULL,
  bytes int,
  widgets_total int NOT NULL DEFAULT 0,
  hidden_state text,
  PRIMARY KEY (created_at, id),
  UNIQUE (workspace_id, id, created_at),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_dashboard_schedule_runs_file_id FOREIGN KEY (workspace_id, file_id) REFERENCES files (workspace_id, id),
  CONSTRAINT fk_dashboard_schedule_runs_schedule_id FOREIGN KEY (workspace_id, schedule_id) REFERENCES dashboard_schedules (workspace_id, id) ON DELETE CASCADE
) PARTITION BY RANGE (created_at);
CREATE INDEX ix_dashboard_schedule_runs_schedule ON dashboard_schedule_runs (workspace_id, schedule_id, created_at DESC);
CREATE INDEX ix_dashboard_schedule_runs_file_id ON dashboard_schedule_runs (workspace_id, file_id) WHERE file_id IS NOT NULL;

CREATE TABLE dashboard_schedule_runs_default PARTITION OF dashboard_schedule_runs DEFAULT;
INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to) VALUES ('dashboard_schedule_runs_default', 'dashboard_schedule_runs', 'M', '-infinity', 'infinity');
INSERT INTO partition_gate (parent_table, default_rows) VALUES ('dashboard_schedule_runs', 0);
SET LOCAL ROLE draqen_definer;
GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO SESSION_USER;
RESET ROLE;
CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON dashboard_schedule_runs_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('dashboard_schedule_runs');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON dashboard_schedule_runs_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('dashboard_schedule_runs');
SET LOCAL ROLE draqen_definer;
REVOKE EXECUTE ON FUNCTION ops.partition_default_guard() FROM SESSION_USER;
RESET ROLE;
ALTER TABLE dashboard_schedule_runs_default ENABLE ROW LEVEL SECURITY;
ALTER TABLE dashboard_schedule_runs_default FORCE ROW LEVEL SECURITY;

CREATE TABLE dashboard_role_templates (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  role_id uuid NOT NULL,
  dashboard_id uuid NOT NULL,
  auto_provision boolean NOT NULL DEFAULT true,
  set_as_home boolean NOT NULL DEFAULT false,
  sort_key text COLLATE "C" NOT NULL,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  UNIQUE (role_id, dashboard_id),
  CONSTRAINT fk_dashboard_role_templates_role_id FOREIGN KEY (workspace_id, role_id) REFERENCES roles (workspace_id, id),
  CONSTRAINT fk_dashboard_role_templates_dashboard_id FOREIGN KEY (workspace_id, dashboard_id) REFERENCES dashboards (workspace_id, id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON dashboard_role_templates FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_dashboard_role_templates_role ON dashboard_role_templates (workspace_id, role_id);
CREATE INDEX ix_dashboard_role_templates_dashboard ON dashboard_role_templates (workspace_id, dashboard_id);

ALTER TABLE dashboards ENABLE ROW LEVEL SECURITY;
ALTER TABLE dashboards FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON dashboards USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE dashboard_widgets ENABLE ROW LEVEL SECURITY;
ALTER TABLE dashboard_widgets FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON dashboard_widgets USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE dashboard_shares ENABLE ROW LEVEL SECURITY;
ALTER TABLE dashboard_shares FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON dashboard_shares USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE dashboard_schedules ENABLE ROW LEVEL SECURITY;
ALTER TABLE dashboard_schedules FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON dashboard_schedules USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE dashboard_schedule_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE dashboard_schedule_runs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON dashboard_schedule_runs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE dashboard_role_templates ENABLE ROW LEVEL SECURITY;
ALTER TABLE dashboard_role_templates FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON dashboard_role_templates USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE POLICY member_type_guard ON dashboards AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal' OR EXISTS (SELECT 1 FROM dashboard_shares s WHERE s.workspace_id = dashboards.workspace_id AND s.dashboard_id = dashboards.id AND s.target_type = 'customer'));

REVOKE ALL ON dashboards, dashboard_widgets, dashboard_shares, dashboard_schedules, dashboard_schedule_runs, dashboard_schedule_runs_default, dashboard_role_templates FROM PUBLIC;

GRANT SELECT, INSERT, UPDATE, DELETE ON dashboards, dashboard_widgets, dashboard_shares, dashboard_schedules, dashboard_role_templates TO draqen_app;

GRANT SELECT, INSERT, UPDATE ON dashboard_schedule_runs, dashboard_schedule_runs_default TO draqen_app;

REVOKE DELETE ON dashboard_schedule_runs, dashboard_schedule_runs_default FROM draqen_app;
