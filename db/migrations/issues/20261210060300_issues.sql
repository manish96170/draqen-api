-- +module: issues
-- +phase: expand
-- Owner: F04 (F04-U50, data-model 02 section 11 step 003 and the DEC-4 side tables). issues (3.6), issue_support (3.6a) and issue_stats (3.6b) with their triggers: issues_touch,
-- issues_status_guard, the three statement triggers issues_counts_ins, issues_counts_upd and issues_counts_del (3.1b), issues_parent_guard and issues_counters (S-7).
-- Foreign keys created here: workspace, team, issue type, resolution, parent and merge target (self), security level and the member references (identity, config and this
-- module run earlier). NOT created here (the module of the parent table adds each one NOT VALID, then VALIDATE): status_id (workflow), project_id, milestone_id (planning),
-- cycle_id (cycles), customer_id, requester_contact_id (customers), intake_source_id (email), import_job_id (an import module). The columns exist, their FK-support indexes are in
-- the index file. The sla, demand and storage-tier columns are not on issues: SLA and demand live on issue_support (DEC-4), the tier columns belong to the archive feature.
-- Surrogate keys: issue_support and issue_stats have the natural key issue_id and no id; both get id with a gen_random_uuid() default, never read, only for UNIQUE (workspace_id, id).
-- issues_status_guard is a STUB (OPEN item of the PR): the workflow check needs statuses and workflows (F06-01, module workflow, not built). Until F06-01 replaces the function with
-- CREATE OR REPLACE, the guard only maintains started_at, completed_at and canceled_at from the status_category the writer sets (the data model allows the stub, 02 step 003).
-- issues_touch: counter-only updates (is_support_item, sync_id, status_category with the started, completed and canceled stamps, assignee_id, sort_key and the generated columns search, title_text and priority_sort) leave version and updated_at alone; a change of any
-- other column bumps both. Rich text (the six description, acceptance criteria and resolution notes columns) bumps content_version and updated_at but NOT version (R2-O1).
-- issues_parent_guard reads the workspace setting issues.max_sub_issue_depth (default 5, 02 8b); the role draqen_bulk_import is limited by the column cap 9 only and detaches a
-- cross-team parent instead of failing (3.6.4). issues_counters keeps child_count and child_done_count of the parent in issue_stats; rollup_* stay 0 at launch (R2-S3).
-- Grants (draqen_app only): issues and the two side tables are read and created; updates are column grants (id, workspace_id, client_id, created_by_*, created_at, depth and the
-- started, completed and canceled stamps are written by triggers or never change). The mode roles (draqen_security_assign, draqen_bulk_import) hold no table privilege here: OPEN item.
-- +goose Up
CREATE TABLE issues (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  team_id uuid NOT NULL,
  number bigint NOT NULL,
  client_id uuid,
  issue_type_id uuid NOT NULL,
  title text NOT NULL,
  title_text text GENERATED ALWAYS AS (lower(btrim(regexp_replace(title, '\s+', ' ', 'g')))) STORED NOT NULL,
  description_json jsonb,
  description_text text,
  acceptance_criteria_json jsonb,
  acceptance_criteria_text text,
  resolution_notes_json jsonb,
  resolution_notes_text text,
  status_id uuid NOT NULL,
  status_category text NOT NULL,
  priority smallint NOT NULL DEFAULT 0,
  priority_sort smallint GENERATED ALWAYS AS (CASE priority WHEN 0 THEN 5 ELSE priority END) STORED NOT NULL,
  assignee_id uuid,
  created_by_id uuid,
  created_by_type text NOT NULL DEFAULT 'user',
  reporter_id uuid,
  customer_id uuid,
  requester_contact_id uuid,
  merged_into_issue_id uuid,
  parent_id uuid,
  depth smallint NOT NULL DEFAULT 0,
  project_id uuid,
  milestone_id uuid,
  cycle_id uuid,
  estimate_points numeric(8,2),
  original_estimate_s int,
  remaining_estimate_s int,
  start_date date,
  due_date date,
  sort_key text COLLATE "C" NOT NULL,
  resolution_id uuid,
  triage_state text,
  triage_entered_at timestamptz,
  triage_snoozed_until timestamptz,
  triaged_at timestamptz,
  triaged_by_id uuid,
  channel text,
  intake_source_id uuid,
  started_at timestamptz,
  completed_at timestamptz,
  canceled_at timestamptz,
  is_support_item boolean NOT NULL DEFAULT false,
  visibility text NOT NULL DEFAULT 'internal',
  security_level_id uuid,
  custom jsonb NOT NULL DEFAULT '{}',
  origin text NOT NULL DEFAULT 'native',
  origin_source text,
  imported_at timestamptz,
  import_job_id uuid,
  sync_id bigint,
  source_lang text,
  search tsvector GENERATED ALWAYS AS (
    setweight(to_tsvector('simple', coalesce(title, '')), 'A') || setweight(to_tsvector('simple', left(coalesce(description_text, ''), 200000)), 'B')
    || setweight(to_tsvector('simple', left(coalesce(acceptance_criteria_text, ''), 100000) || ' ' || left(coalesce(resolution_notes_text, ''), 100000)), 'C')) STORED NOT NULL,
  version int NOT NULL DEFAULT 1,
  content_version int NOT NULL DEFAULT 0,
  archived_at timestamptz,
  archived_by_id uuid,
  deleted_at timestamptz,
  deleted_by_type text,
  deleted_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (team_id, number),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_issues_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_issue_type_id FOREIGN KEY (workspace_id, issue_type_id) REFERENCES issue_types (workspace_id, id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_resolution_id FOREIGN KEY (workspace_id, resolution_id) REFERENCES resolutions (workspace_id, id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_parent_id FOREIGN KEY (workspace_id, parent_id) REFERENCES issues (workspace_id, id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_merged_into_issue_id FOREIGN KEY (workspace_id, merged_into_issue_id) REFERENCES issues (workspace_id, id) ON DELETE SET NULL (merged_into_issue_id),
  CONSTRAINT fk_issues_security_level_id FOREIGN KEY (workspace_id, security_level_id) REFERENCES security_levels (workspace_id, id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_assignee_id FOREIGN KEY (workspace_id, assignee_id) REFERENCES workspace_members (workspace_id, user_id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_created_by_id FOREIGN KEY (workspace_id, created_by_id) REFERENCES workspace_members (workspace_id, user_id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_reporter_id FOREIGN KEY (workspace_id, reporter_id) REFERENCES workspace_members (workspace_id, user_id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_triaged_by_id FOREIGN KEY (workspace_id, triaged_by_id) REFERENCES workspace_members (workspace_id, user_id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_archived_by_id FOREIGN KEY (workspace_id, archived_by_id) REFERENCES workspace_members (workspace_id, user_id) ON DELETE RESTRICT,
  CHECK (number > 0),
  CHECK (char_length(btrim(title)) BETWEEN 1 AND 500),
  CHECK (octet_length(description_text) <= 1048576),
  CHECK (octet_length(acceptance_criteria_text) <= 1048576),
  CHECK (octet_length(resolution_notes_text) <= 1048576),
  CHECK (status_category IN ('triage', 'backlog', 'unstarted', 'started', 'completed', 'canceled')),
  CHECK (priority BETWEEN 0 AND 4),
  CHECK (created_by_type IN ('user', 'api_key', 'app', 'rule', 'loop', 'integration', 'sync', 'import', 'system', 'share_link')),
  CHECK (deleted_by_type IS NULL OR deleted_by_type IN ('user', 'api_key', 'app', 'rule', 'loop', 'integration', 'sync', 'import', 'system', 'share_link')),
  CHECK (parent_id <> id),
  CHECK (merged_into_issue_id IS NULL OR merged_into_issue_id <> id),
  CHECK (depth BETWEEN 0 AND 9),
  CHECK (estimate_points >= 0),
  CHECK (original_estimate_s >= 0),
  CHECK (remaining_estimate_s >= 0),
  CHECK (start_date IS NULL OR due_date IS NULL OR start_date <= due_date),
  CHECK (triage_state IS NULL OR triage_state IN ('pending', 'snoozed', 'accepted', 'declined', 'duplicate')),
  CHECK (triage_state IS NULL OR triage_entered_at IS NOT NULL),
  CHECK (triage_state IS DISTINCT FROM 'snoozed' OR triage_snoozed_until IS NOT NULL),
  CHECK (channel IS NULL OR channel IN ('email', 'form', 'slack', 'api', 'web', 'import')),
  CHECK (status_category = 'completed' OR completed_at IS NULL),
  CHECK (status_category = 'canceled' OR canceled_at IS NULL),
  CHECK (visibility IN ('internal', 'customer_shared')),
  CHECK (origin IN ('native', 'imported', 'synced')),
  CHECK (origin = 'native' OR origin_source IS NOT NULL),
  CHECK (pg_column_size(custom) < 65536),
  CHECK (char_length(source_lang) <= 10),
  CHECK (version >= 1),
  CHECK (content_version >= 0)
) WITH (fillfactor = 85);
CREATE UNIQUE INDEX ux_issues_client_id ON issues (workspace_id, created_by_type, created_by_id, client_id) NULLS NOT DISTINCT WHERE client_id IS NOT NULL;

CREATE TABLE issue_support (
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  team_id uuid NOT NULL,
  last_customer_reply_at timestamptz,
  last_agent_reply_at timestamptz,
  sla_next_due_at timestamptz,
  sla_state text NOT NULL DEFAULT 'none',
  has_sla boolean GENERATED ALWAYS AS (sla_state <> 'none') STORED NOT NULL,
  demand_customer_count int NOT NULL DEFAULT 0,
  demand_request_count int NOT NULL DEFAULT 0,
  demand_revenue_cents bigint NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (issue_id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, issue_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_support_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_support_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CHECK (sla_state IN ('none', 'ok', 'at_risk', 'breached', 'paused', 'met')),
  CHECK (demand_customer_count >= 0 AND demand_request_count >= 0 AND demand_revenue_cents >= 0)
) WITH (fillfactor = 85);
CREATE INDEX ix_issue_support_team_sla ON issue_support (workspace_id, team_id, sla_next_due_at, issue_id) WHERE sla_next_due_at IS NOT NULL;
CREATE INDEX ix_issue_support_sla_state ON issue_support (workspace_id, sla_state, issue_id) WHERE sla_state <> 'none';
CREATE INDEX ix_issue_support_demand ON issue_support (workspace_id, team_id, demand_customer_count DESC, issue_id DESC) WHERE demand_customer_count > 0;
CREATE INDEX ix_issue_support_demand_rev ON issue_support (workspace_id, demand_revenue_cents DESC, issue_id DESC) WHERE demand_request_count > 0;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON issue_support FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE issue_stats (
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  child_count int NOT NULL DEFAULT 0,
  child_done_count int NOT NULL DEFAULT 0,
  comment_count int NOT NULL DEFAULT 0,
  external_comment_count int NOT NULL DEFAULT 0,
  attachment_count int NOT NULL DEFAULT 0,
  customer_attachment_count int NOT NULL DEFAULT 0,
  time_spent_s int NOT NULL DEFAULT 0,
  rollup_points numeric(10,2) NOT NULL DEFAULT 0,
  rollup_original_estimate_s int NOT NULL DEFAULT 0,
  rollup_remaining_estimate_s int NOT NULL DEFAULT 0,
  rollup_time_spent_s int NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (issue_id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, issue_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_stats_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE
) WITH (fillfactor = 70);

CREATE FUNCTION issues.trg_touch() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_counter text[] := ARRAY['status_category', 'assignee_id', 'sort_key', 'search', 'title_text', 'priority_sort', 'started_at', 'completed_at', 'canceled_at', 'is_support_item', 'sync_id', 'version', 'content_version', 'updated_at',
    'description_json', 'description_text', 'acceptance_criteria_json', 'acceptance_criteria_text', 'resolution_notes_json', 'resolution_notes_text'];
  v_content boolean;
BEGIN
  v_content := (NEW.description_json, NEW.description_text, NEW.acceptance_criteria_json, NEW.acceptance_criteria_text, NEW.resolution_notes_json, NEW.resolution_notes_text)
    IS DISTINCT FROM (OLD.description_json, OLD.description_text, OLD.acceptance_criteria_json, OLD.acceptance_criteria_text, OLD.resolution_notes_json, OLD.resolution_notes_text);
  NEW.version := OLD.version;
  NEW.updated_at := OLD.updated_at;
  NEW.content_version := OLD.content_version;
  IF to_jsonb(NEW) - v_counter IS DISTINCT FROM to_jsonb(OLD) - v_counter THEN
    NEW.version := OLD.version + 1;
    NEW.updated_at := now();
  END IF;
  IF v_content THEN
    NEW.content_version := OLD.content_version + 1;
    NEW.updated_at := now();
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER issues_touch BEFORE UPDATE ON issues FOR EACH ROW EXECUTE FUNCTION issues.trg_touch();

CREATE FUNCTION issues.trg_status_guard() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF TG_OP = 'UPDATE' AND NEW.status_category IS NOT DISTINCT FROM OLD.status_category THEN
    RETURN NEW;
  END IF;
  IF NEW.status_category = 'started' AND NEW.started_at IS NULL THEN
    NEW.started_at := now();
  END IF;
  IF NEW.status_category = 'completed' THEN
    IF NEW.completed_at IS NULL OR (TG_OP = 'UPDATE' AND NEW.completed_at IS NOT DISTINCT FROM OLD.completed_at) THEN
      NEW.completed_at := now();
    END IF;
  ELSE
    NEW.completed_at := NULL;
  END IF;
  IF NEW.status_category = 'canceled' THEN
    IF NEW.canceled_at IS NULL OR (TG_OP = 'UPDATE' AND NEW.canceled_at IS NOT DISTINCT FROM OLD.canceled_at) THEN
      NEW.canceled_at := now();
    END IF;
  ELSE
    NEW.canceled_at := NULL;
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER issues_status_guard BEFORE INSERT OR UPDATE OF status_id, status_category, team_id, issue_type_id ON issues FOR EACH ROW EXECUTE FUNCTION issues.trg_status_guard();

CREATE FUNCTION issues.trg_parent_guard() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_bulk boolean := current_user = 'draqen_bulk_import';
  v_parent record;
  v_cap int;
  v_walk uuid;
  v_hops int := 0;
BEGIN
  IF NEW.parent_id IS NULL THEN
    NEW.depth := 0;
    IF NOT v_bulk AND NOT coalesce((SELECT t.allow_top_level FROM public.issue_types t WHERE t.workspace_id = NEW.workspace_id AND t.id = NEW.issue_type_id), true) THEN
      RAISE EXCEPTION 'issue type % must have a parent', NEW.issue_type_id USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
  END IF;
  SELECT p.team_id, p.depth, p.issue_type_id INTO v_parent FROM public.issues p WHERE p.workspace_id = NEW.workspace_id AND p.id = NEW.parent_id;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'parent issue % does not exist', NEW.parent_id USING ERRCODE = '23503';
  END IF;
  IF v_parent.team_id <> NEW.team_id THEN
    IF NOT v_bulk THEN
      RAISE EXCEPTION 'parent_cross_team' USING ERRCODE = '23514';
    END IF;
    RAISE WARNING 'parent_cross_team: parent of issue % detached', NEW.id;
    NEW.parent_id := NULL;
    NEW.depth := 0;
    RETURN NEW;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM public.issue_type_rules r WHERE r.workspace_id = NEW.workspace_id AND r.parent_type_id = v_parent.issue_type_id AND r.child_type_id = NEW.issue_type_id) THEN
    RAISE EXCEPTION 'issue type % may not be a child of type %', NEW.issue_type_id, v_parent.issue_type_id USING ERRCODE = '23514';
  END IF;
  v_walk := NEW.parent_id;
  WHILE v_walk IS NOT NULL AND v_hops <= 10 LOOP
    IF v_walk = NEW.id THEN
      RAISE EXCEPTION 'parent_cycle' USING ERRCODE = '23514';
    END IF;
    SELECT p.parent_id INTO v_walk FROM public.issues p WHERE p.workspace_id = NEW.workspace_id AND p.id = v_walk;
    v_hops := v_hops + 1;
  END LOOP;
  v_cap := CASE WHEN v_bulk THEN 9 ELSE least(9, coalesce((SELECT (s.value #>> '{}')::int FROM public.settings s
    WHERE s.workspace_id = NEW.workspace_id AND s.scope_type = 'workspace' AND s.scope_id = NEW.workspace_id AND s.key = 'issues.max_sub_issue_depth'), 5)) END;
  NEW.depth := v_parent.depth + 1;
  IF NEW.depth > v_cap THEN
    RAISE EXCEPTION 'depth_exceeded: %', v_cap USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER issues_parent_guard BEFORE INSERT OR UPDATE OF parent_id, issue_type_id, team_id ON issues FOR EACH ROW EXECUTE FUNCTION issues.trg_parent_guard();

CREATE FUNCTION issues.trg_counts_ins() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  WITH d AS (SELECT workspace_id, team_id, status_category, count(*)::bigint AS delta FROM n
      WHERE deleted_at IS NULL AND archived_at IS NULL AND security_level_id IS NULL GROUP BY 1, 2, 3)
  INSERT INTO public.team_issue_counts AS c (workspace_id, team_id, status_category, n)
    SELECT workspace_id, team_id, status_category, delta FROM d ORDER BY team_id, status_category
    ON CONFLICT (team_id, status_category) DO UPDATE SET n = c.n + EXCLUDED.n;
  RETURN NULL;
END
$f$;
CREATE FUNCTION issues.trg_counts_upd() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  WITH d AS (SELECT workspace_id, team_id, status_category, sum(delta)::bigint AS delta FROM (
        SELECT workspace_id, team_id, status_category, 1 AS delta FROM n WHERE deleted_at IS NULL AND archived_at IS NULL AND security_level_id IS NULL
        UNION ALL
        SELECT workspace_id, team_id, status_category, -1 FROM o WHERE deleted_at IS NULL AND archived_at IS NULL AND security_level_id IS NULL) x
      GROUP BY 1, 2, 3 HAVING sum(delta) <> 0)
  INSERT INTO public.team_issue_counts AS c (workspace_id, team_id, status_category, n)
    SELECT workspace_id, team_id, status_category, greatest(delta, 0) FROM d ORDER BY team_id, status_category
    ON CONFLICT (team_id, status_category) DO UPDATE SET n = c.n + (SELECT d.delta FROM d WHERE d.team_id = EXCLUDED.team_id AND d.status_category = EXCLUDED.status_category);
  RETURN NULL;
END
$f$;
CREATE FUNCTION issues.trg_counts_del() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  WITH d AS (SELECT workspace_id, team_id, status_category, -count(*)::bigint AS delta FROM o
      WHERE deleted_at IS NULL AND archived_at IS NULL AND security_level_id IS NULL GROUP BY 1, 2, 3)
  INSERT INTO public.team_issue_counts AS c (workspace_id, team_id, status_category, n)
    SELECT workspace_id, team_id, status_category, 0 FROM d ORDER BY team_id, status_category
    ON CONFLICT (team_id, status_category) DO UPDATE SET n = c.n + (SELECT d.delta FROM d WHERE d.team_id = EXCLUDED.team_id AND d.status_category = EXCLUDED.status_category);
  RETURN NULL;
END
$f$;
CREATE TRIGGER issues_counts_ins AFTER INSERT ON issues REFERENCING NEW TABLE AS n FOR EACH STATEMENT EXECUTE FUNCTION issues.trg_counts_ins();
CREATE TRIGGER issues_counts_upd AFTER UPDATE ON issues REFERENCING OLD TABLE AS o NEW TABLE AS n FOR EACH STATEMENT EXECUTE FUNCTION issues.trg_counts_upd();
CREATE TRIGGER issues_counts_del AFTER DELETE ON issues REFERENCING OLD TABLE AS o FOR EACH STATEMENT EXECUTE FUNCTION issues.trg_counts_del();

CREATE FUNCTION issues.stats_recount_children(p_ws uuid, p_issue uuid) RETURNS void LANGUAGE sql SET search_path = pg_catalog, public AS $f$
  INSERT INTO public.issue_stats (workspace_id, issue_id, child_count, child_done_count)
  SELECT p.workspace_id, p.id, count(c.id) FILTER (WHERE c.status_category <> 'canceled'), count(c.id) FILTER (WHERE c.status_category = 'completed')
  FROM public.issues p
  LEFT JOIN public.issues c ON c.workspace_id = p.workspace_id AND c.parent_id = p.id AND c.deleted_at IS NULL AND (c.security_level_id IS NULL OR c.security_level_id = p.security_level_id)
  WHERE p.workspace_id = p_ws AND p.id = p_issue GROUP BY p.workspace_id, p.id
  ON CONFLICT (issue_id) DO UPDATE SET child_count = EXCLUDED.child_count, child_done_count = EXCLUDED.child_done_count, updated_at = now()
$f$;
CREATE FUNCTION issues.trg_counters() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF TG_OP IN ('UPDATE', 'DELETE') AND OLD.parent_id IS NOT NULL THEN
    PERFORM issues.stats_recount_children(OLD.workspace_id, OLD.parent_id);
  END IF;
  IF TG_OP IN ('INSERT', 'UPDATE') AND NEW.parent_id IS NOT NULL AND (TG_OP = 'INSERT' OR NEW.parent_id IS DISTINCT FROM OLD.parent_id) THEN
    PERFORM issues.stats_recount_children(NEW.workspace_id, NEW.parent_id);
  END IF;
  IF TG_OP = 'UPDATE' AND NEW.security_level_id IS DISTINCT FROM OLD.security_level_id THEN
    PERFORM issues.stats_recount_children(NEW.workspace_id, NEW.id);
    IF NEW.parent_id IS NOT NULL AND NEW.parent_id IS NOT DISTINCT FROM OLD.parent_id THEN
      PERFORM issues.stats_recount_children(NEW.workspace_id, NEW.parent_id);
    END IF;
  ELSIF TG_OP = 'UPDATE' AND NEW.parent_id IS NOT NULL AND NEW.parent_id IS NOT DISTINCT FROM OLD.parent_id
    AND (NEW.status_category, NEW.deleted_at) IS DISTINCT FROM (OLD.status_category, OLD.deleted_at) THEN
    PERFORM issues.stats_recount_children(NEW.workspace_id, NEW.parent_id);
  END IF;
  RETURN NULL;
END
$f$;
CREATE TRIGGER issues_counters AFTER INSERT OR UPDATE OF parent_id, status_category, deleted_at, security_level_id OR DELETE ON issues FOR EACH ROW EXECUTE FUNCTION issues.trg_counters();

CREATE FUNCTION issues.trg_support_team() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  UPDATE public.issue_support SET team_id = NEW.team_id WHERE workspace_id = NEW.workspace_id AND issue_id = NEW.id;
  RETURN NULL;
END
$f$;
CREATE TRIGGER issues_support_team AFTER UPDATE OF team_id ON issues FOR EACH ROW EXECUTE FUNCTION issues.trg_support_team();

REVOKE ALL ON FUNCTION issues.trg_touch(), issues.trg_status_guard(), issues.trg_parent_guard(), issues.trg_counts_ins(), issues.trg_counts_upd(), issues.trg_counts_del(),
  issues.stats_recount_children(uuid, uuid), issues.trg_counters(), issues.trg_support_team() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION issues.stats_recount_children(uuid, uuid) TO draqen_app;
REVOKE ALL ON issues, issue_support, issue_stats FROM PUBLIC;
GRANT SELECT, INSERT, DELETE ON issues TO draqen_app;
GRANT UPDATE (team_id, number, issue_type_id, title, description_json, description_text, acceptance_criteria_json, acceptance_criteria_text, resolution_notes_json, resolution_notes_text,
  status_id, status_category, priority, assignee_id, reporter_id, customer_id, requester_contact_id, merged_into_issue_id, parent_id, project_id, milestone_id, cycle_id, estimate_points,
  original_estimate_s, remaining_estimate_s, start_date, due_date, sort_key, resolution_id, triage_state, triage_entered_at, triage_snoozed_until, triaged_at, triaged_by_id, channel,
  intake_source_id, is_support_item, visibility, security_level_id, custom, origin, origin_source, imported_at, import_job_id, sync_id, source_lang, archived_at, archived_by_id,
  deleted_at, deleted_by_type, deleted_by_id) ON issues TO draqen_app;
GRANT SELECT, INSERT ON issue_support, issue_stats TO draqen_app;
GRANT UPDATE (team_id, last_customer_reply_at, last_agent_reply_at, sla_next_due_at, sla_state, demand_customer_count, demand_request_count, demand_revenue_cents, updated_at) ON issue_support TO draqen_app;
GRANT UPDATE (child_count, child_done_count, comment_count, external_comment_count, attachment_count, customer_attachment_count, time_spent_s, rollup_points,
  rollup_original_estimate_s, rollup_remaining_estimate_s, rollup_time_spent_s, updated_at) ON issue_stats TO draqen_app;
