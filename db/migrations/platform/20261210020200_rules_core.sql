-- +module: platform
-- +phase: expand
-- Owner: F00 (U108, second file). rules, rule_scope_items, rule_references, rule_schedules, rule_delays, rule_chain_visits, rule_stats_daily (tenant tables),
-- rule_templates and gate_types (INST-RO registries) of data-model 06 sections 3.1 to 3.4 and 3.7 to 3.11. rule_runs and rule_run_actions are the next file.
-- Tenant tables: ENABLE and FORCE RLS with the DEC-1 ws_isolation policy and UNIQUE (workspace_id, id); ids have no default (callers supply UUIDv7). Tables whose
-- model key has no id (rule_scope_items, rule_references, rule_schedules, rule_chain_visits, rule_stats_daily) get a surrogate id with a gen_random_uuid() default,
-- only for that unique (same open convention question as U81, U105 and U112); their model primary keys are kept. rule_chain_visits is UNLOGGED (3.8).
-- Foreign keys exactly as docs ddl 06: (workspace_id, rule_id) -> rules on rule_schedules, rule_references, rule_delays and rule_chain_visits, and
-- (workspace_id, config_version_id) -> config_versions on rules (the model says config_versions(id); OPEN). Not created: rules.owner_id -> users(id) and
-- rules.run_as_role_id -> roles (users and roles are created by F02-48, which adds them), and the model-only FKs of rule_scope_items and rule_stats_daily
-- to rules (docs ddl 06 has none; OPEN: the model says ON DELETE CASCADE for rule_scope_items). The gin (name gin_trgm_ops) search index of rules is not created (no
-- migration installs pg_trgm; OPEN). rule_templates.min_plan is plain text (the model gives no FK).
-- Registries: rule_templates and gate_types have no workspace_id and no RLS; draqen_app reads them (SELECT only), nothing writes them but the migration role.
-- gate_types is the registry that F03-37 references with workflow_gates.gate_type -> gate_types(key) (decision D): this file does not need workflow_gates.
-- Seeds: the four gate types (03 section 3.5 JSON schemas, comment_required added to the three of 06 3.11, 03 section 13) and the eight rule template keys of
-- 3.10 with provisional definitions that use the 3.1.1 grammar and {{param.*}} placeholders; the exact definitions are owned by F18-18 (OPEN).
-- Grants (draqen_app only; nothing for PUBLIC or any other role): rules, rule_schedules, rule_delays, rule_stats_daily are read, created, edited and deleted
-- (soft-deleted rules are purged after 30 days, resolved delays after 30 days, stats after 400 days); rule_scope_items and rule_references are rebuilt on publish
-- (no UPDATE); rule_chain_visits is insert, read and delete (the 1 hour purge). The sweeps (tick-rule-schedules, tick-rule-delays) run as draqen_system whose
-- access belongs to the unit that writes them (OPEN).
-- +goose Up

CREATE TABLE rules (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  description text,
  kind text NOT NULL DEFAULT 'automation' CHECK (kind IN ('automation', 'channel_route', 'git_mapping', 'system')),
  managed_by_type text CHECK (managed_by_type IN ('channel_route', 'git_status_mapping', 'blueprint')),
  managed_by_id uuid,
  is_enabled boolean NOT NULL DEFAULT false,
  pause_reason text CHECK (pause_reason IN ('plan_limit', 'consecutive_failures', 'owner_lost', 'broken_reference', 'admin')),
  paused_at timestamptz,
  trigger_type text NOT NULL CHECK (trigger_type IN ('issue_created', 'issue_updated', 'issue_status_changed', 'issue_field_changed', 'comment_added', 'schedule',
    'sla_warning', 'sla_breached', 'git_pr_event', 'incoming_webhook', 'issue_triage_entered')),
  definition jsonb NOT NULL CHECK (jsonb_typeof(definition) = 'object'),
  definition_schema smallint NOT NULL DEFAULT 1,
  definition_hash bytea NOT NULL,
  config_version_id uuid,
  published_version_no int NOT NULL DEFAULT 0 CHECK (published_version_no >= 0),
  has_draft boolean NOT NULL DEFAULT false,
  sort_key text COLLATE "C" NOT NULL,
  stop_processing boolean NOT NULL DEFAULT false,
  run_as_type text NOT NULL DEFAULT 'system' CHECK (run_as_type IN ('system', 'owner', 'role')),
  run_as_role_id uuid,
  owner_id uuid NOT NULL,
  owner_lost_at timestamptz,
  max_chain_depth smallint CHECK (max_chain_depth BETWEEN 1 AND 10),
  allow_rule_origin_events boolean NOT NULL DEFAULT false,
  consecutive_failures int NOT NULL DEFAULT 0 CHECK (consecutive_failures >= 0),
  auto_disable_after int NOT NULL DEFAULT 10 CHECK (auto_disable_after BETWEEN 1 AND 100),
  debug_until timestamptz,
  last_run_at timestamptz,
  last_run_status text,
  is_template boolean NOT NULL DEFAULT false,
  template_key text,
  step_count smallint NOT NULL DEFAULT 0 CHECK (step_count >= 0),
  action_count smallint NOT NULL DEFAULT 0 CHECK (action_count >= 0),
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'api_key', 'app', 'rule', 'loop', 'integration', 'sync', 'import', 'system', 'share_link')),
  created_by_id uuid,
  deleted_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  CHECK (run_as_type <> 'role' OR run_as_role_id IS NOT NULL),
  CHECK (NOT (is_template AND is_enabled)),
  FOREIGN KEY (workspace_id, config_version_id) REFERENCES config_versions (workspace_id, id)
);
CREATE UNIQUE INDEX ux_rules_name ON rules (workspace_id, lower(name)) WHERE deleted_at IS NULL AND NOT is_template;
CREATE INDEX ix_rules_dispatch ON rules (workspace_id, trigger_type, sort_key, id) WHERE is_enabled AND pause_reason IS NULL AND deleted_at IS NULL AND NOT is_template;
CREATE INDEX ix_rules_owner ON rules (workspace_id, owner_id) WHERE deleted_at IS NULL;
CREATE INDEX ix_rules_last_run ON rules (workspace_id, last_run_status, last_run_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX ix_rules_paused ON rules (workspace_id, pause_reason) WHERE pause_reason IS NOT NULL;
CREATE INDEX ix_rules_managed_by ON rules (workspace_id, managed_by_type, managed_by_id) WHERE managed_by_id IS NOT NULL;
CREATE INDEX ix_rules_config_version_id ON rules (workspace_id, config_version_id) WHERE config_version_id IS NOT NULL;
CREATE INDEX ix_rules_run_as_role_id ON rules (workspace_id, run_as_role_id) WHERE run_as_role_id IS NOT NULL;

CREATE TABLE rule_scope_items (
  workspace_id uuid NOT NULL,
  rule_id uuid NOT NULL,
  scope_type text NOT NULL CHECK (scope_type IN ('team', 'issue_type', 'project', 'actor_group')),
  scope_id uuid NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (rule_id, scope_type, scope_id),
  UNIQUE (workspace_id, id)
);
CREATE INDEX ix_rule_scope_items_scope ON rule_scope_items (workspace_id, scope_type, scope_id);

CREATE TABLE rule_references (
  workspace_id uuid NOT NULL,
  rule_id uuid NOT NULL,
  ref_type text NOT NULL CHECK (ref_type IN ('field', 'custom_field', 'status', 'label', 'team', 'user', 'group', 'role', 'issue_type', 'project', 'integration', 'channel_target', 'webhook')),
  ref_id uuid NOT NULL,
  path text NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (rule_id, ref_type, ref_id, path),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, rule_id) REFERENCES rules (workspace_id, id)
);
CREATE INDEX ix_rule_references_ref ON rule_references (workspace_id, ref_type, ref_id);

CREATE TABLE rule_schedules (
  rule_id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  kind text NOT NULL CHECK (kind IN ('cron', 'interval', 'relative_to_field')),
  cron text,
  timezone text NOT NULL DEFAULT 'UTC',
  interval_s int CHECK (interval_s >= 300),
  relative jsonb,
  next_fire_at timestamptz,
  last_tick_at timestamptz,
  claimed_by text,
  claimed_until timestamptz,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (rule_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, rule_id) REFERENCES rules (workspace_id, id)
);
CREATE INDEX ix_rule_schedules_next_fire ON rule_schedules (next_fire_at) WHERE next_fire_at IS NOT NULL;

CREATE TABLE rule_delays (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  rule_id uuid NOT NULL,
  rule_version_no int NOT NULL,
  run_id uuid NOT NULL,
  run_created_at timestamptz NOT NULL,
  step_id text NOT NULL,
  resume_path text NOT NULL,
  subject_type text NOT NULL,
  subject_id uuid NOT NULL,
  trigger_event_id uuid,
  context jsonb NOT NULL CHECK (jsonb_typeof(context) = 'object'),
  chain_id uuid NOT NULL,
  chain_depth smallint NOT NULL,
  recheck boolean NOT NULL DEFAULT true,
  resume_at timestamptz NOT NULL,
  state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'claimed', 'fired', 'canceled', 'expired', 'error')),
  claimed_by text,
  claimed_until timestamptz,
  fired_at timestamptz,
  cancel_reason text CHECK (cancel_reason IN ('condition_false', 'rule_disabled', 'rule_changed', 'issue_deleted', 'manual', 'expired')),
  external_schedule_id text,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (run_id, step_id),
  CHECK (resume_at <= created_at + interval '365 days'),
  FOREIGN KEY (workspace_id, rule_id) REFERENCES rules (workspace_id, id)
);
CREATE INDEX ix_rule_delays_pending ON rule_delays (resume_at) WHERE state = 'pending';
CREATE INDEX ix_rule_delays_rule ON rule_delays (workspace_id, rule_id, state);
CREATE INDEX ix_rule_delays_subject ON rule_delays (workspace_id, subject_type, subject_id) WHERE state = 'pending';

CREATE TABLE rule_chain_visits (
  chain_id uuid NOT NULL,
  rule_id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  depth smallint NOT NULL CHECK (depth >= 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (chain_id, rule_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, rule_id) REFERENCES rules (workspace_id, id)
);
CREATE INDEX ix_rule_chain_visits_created ON rule_chain_visits (created_at);
CREATE INDEX ix_rule_chain_visits_rule_id ON rule_chain_visits (workspace_id, rule_id);
ALTER TABLE rule_chain_visits SET UNLOGGED;

CREATE TABLE rule_stats_daily (
  workspace_id uuid NOT NULL,
  rule_id uuid NOT NULL,
  day date NOT NULL,
  runs int NOT NULL DEFAULT 0 CHECK (runs >= 0),
  errors int NOT NULL DEFAULT 0 CHECK (errors >= 0),
  blocked int NOT NULL DEFAULT 0 CHECK (blocked >= 0),
  actions int NOT NULL DEFAULT 0 CHECK (actions >= 0),
  total_ms bigint NOT NULL DEFAULT 0 CHECK (total_ms >= 0),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (rule_id, day),
  UNIQUE (workspace_id, id)
);
CREATE INDEX ix_rule_stats_daily_day ON rule_stats_daily (workspace_id, day);

CREATE TABLE rule_templates (
  key text NOT NULL,
  name_i18n jsonb NOT NULL CHECK (jsonb_typeof(name_i18n) = 'object'),
  description_i18n jsonb NOT NULL CHECK (jsonb_typeof(description_i18n) = 'object'),
  category text NOT NULL CHECK (category IN ('support', 'dev', 'hygiene', 'sla')),
  definition jsonb NOT NULL CHECK (jsonb_typeof(definition) = 'object'),
  params_schema jsonb,
  min_plan text NOT NULL,
  position int NOT NULL,
  PRIMARY KEY (key),
  CHECK (key ~ '^[a-z][a-z0-9_]*$')
);

CREATE TABLE gate_types (
  key text NOT NULL,
  params_schema jsonb NOT NULL CHECK (jsonb_typeof(params_schema) = 'object'),
  schema_version int NOT NULL CHECK (schema_version >= 1),
  message_key text NOT NULL,
  requires_entitlement text,
  applicable_on text[] NOT NULL CHECK (applicable_on <> '{}' AND applicable_on <@ ARRAY['transition', 'create']),
  is_builtin boolean NOT NULL,
  PRIMARY KEY (key),
  CHECK (key ~ '^[a-z][a-z0-9_]*$')
);

INSERT INTO gate_types (key, params_schema, schema_version, message_key, requires_entitlement, applicable_on, is_builtin) VALUES
  ('required_fields', '{"type":"object","additionalProperties":false,"properties":{"fields":{"type":"array","minItems":1,"items":{"type":"object","additionalProperties":false,"properties":{"field":{"type":"string"}},"required":["field"]}},"allow_exempt":{"type":"boolean"}},"required":["fields"]}'::jsonb, 1, 'workflow.gate_required_fields', NULL, '{transition,create}', true),
  ('role_in', '{"type":"object","additionalProperties":false,"properties":{"role_ids":{"type":"array","items":{"type":"string","format":"uuid"}},"group_ids":{"type":"array","items":{"type":"string","format":"uuid"}},"member_types":{"type":"array","items":{"type":"string"}}}}'::jsonb, 1, 'workflow.gate_role_in', NULL, '{transition}', true),
  ('pr_merged', '{"type":"object","additionalProperties":false,"properties":{"min_merged_links":{"type":"integer","minimum":1},"link_kinds":{"type":"array","items":{"type":"string"}},"providers":{"type":"array","items":{"enum":["github","gitlab","bitbucket"]}},"all_must_be_merged":{"type":"boolean"}}}'::jsonb, 1, 'workflow.gate_pr_merged', 'integrations_git', '{transition}', true),
  ('comment_required', '{"type":"object","additionalProperties":false,"properties":{"visibility":{"enum":["internal","external"]},"min_length":{"type":"integer","minimum":0},"must_be_new_in_this_change":{"type":"boolean"}}}'::jsonb, 1, 'workflow.gate_comment_required', NULL, '{transition}', true);

INSERT INTO rule_templates (key, name_i18n, description_i18n, category, definition, params_schema, min_plan, position) VALUES
  ('auto_assign_by_component', '{"en": "Auto-assign by component"}'::jsonb, '{"en": "Assign new issues to the owner of their component."}'::jsonb, 'support', '{"v":1,"trigger":{"type":"issue_created"},"steps":[{"id":"a1","kind":"action","type":"issue.set_fields","on_error":"stop","params":{"assignee":"{{param.assignee}}"}}],"layout":null}'::jsonb, '{"type": "object", "additionalProperties": false, "properties": {"assignee": {"type": "string"}}}'::jsonb, 'free', 10),
  ('escalate_on_sla_breach', '{"en": "Escalate on SLA breach"}'::jsonb, '{"en": "Raise the priority and notify the assignee when an SLA is breached."}'::jsonb, 'sla', '{"v":1,"trigger":{"type":"sla_breached"},"steps":[{"id":"a1","kind":"action","type":"issue.set_fields","on_error":"stop","params":{"priority":"{{param.priority}}"}},{"id":"a2","kind":"action","type":"notify","on_error":"continue","params":{"to":["{{issue.assignee.id}}"],"channels":["inbox"],"message":"{{issue.key}} breached its SLA."}}],"layout":null}'::jsonb, '{"type": "object", "additionalProperties": false, "properties": {"priority": {"type": "integer"}}}'::jsonb, 'free', 20),
  ('reopen_on_customer_reply', '{"en": "Reopen on customer reply"}'::jsonb, '{"en": "Move a waiting or resolved issue back to work when the customer replies."}'::jsonb, 'support', '{"v":1,"trigger":{"type":"comment_added"},"steps":[{"id":"c1","kind":"condition","on_false":"stop","filter":{"comment":{"visibility":{"eq":"external"},"author_member_type":{"eq":"customer"}}}},{"id":"a1","kind":"action","type":"issue.set_fields","on_error":"stop","params":{"status":"{{param.status}}"}}],"layout":null}'::jsonb, '{"type": "object", "additionalProperties": false, "properties": {"status": {"type": "string"}}}'::jsonb, 'free', 30),
  ('close_stale_waiting_on_customer', '{"en": "Close stale waiting-on-customer issues"}'::jsonb, '{"en": "Close issues that waited on the customer for too long."}'::jsonb, 'hygiene', '{"v":1,"trigger":{"type":"schedule"},"steps":[{"id":"c1","kind":"condition","on_false":"stop","filter":{"status":{"name":{"eq":"{{param.waiting_status}}"}},"updated":{"age":{"gt":"{{param.after}}"}}}},{"id":"a1","kind":"action","type":"issue.set_fields","on_error":"stop","params":{"status":"{{param.closed_status}}"}}],"layout":null}'::jsonb, '{"type": "object", "additionalProperties": false, "properties": {"waiting_status": {"type": "string"}, "closed_status": {"type": "string"}, "after": {"type": "string"}}}'::jsonb, 'free', 40),
  ('notify_on_high_priority', '{"en": "Notify on high priority"}'::jsonb, '{"en": "Tell the team lead when a high priority issue is created."}'::jsonb, 'support', '{"v":1,"trigger":{"type":"issue_created"},"steps":[{"id":"c1","kind":"condition","on_false":"stop","filter":{"priority":{"lte":2}}},{"id":"a1","kind":"action","type":"notify","on_error":"continue","params":{"to":["{{param.recipient}}"],"channels":["inbox"],"message":"High priority: {{issue.key}} {{issue.title}}"}}],"layout":null}'::jsonb, '{"type": "object", "additionalProperties": false, "properties": {"recipient": {"type": "string"}}}'::jsonb, 'free', 50),
  ('pr_opened_in_review', '{"en": "Pull request opened moves to In Review"}'::jsonb, '{"en": "Move the issue to review when a linked pull request is opened."}'::jsonb, 'dev', '{"v":1,"trigger":{"type":"git_pr_event"},"steps":[{"id":"c1","kind":"condition","on_false":"stop","filter":{"pr_event":{"eq":"opened"}}},{"id":"a1","kind":"action","type":"issue.set_fields","on_error":"stop","params":{"status":"{{param.status}}"}}],"layout":null}'::jsonb, '{"type": "object", "additionalProperties": false, "properties": {"status": {"type": "string"}}}'::jsonb, 'free', 60),
  ('pr_merged_code_merged', '{"en": "Pull request merged moves to Code Merged"}'::jsonb, '{"en": "Move the issue when its linked pull request is merged."}'::jsonb, 'dev', '{"v":1,"trigger":{"type":"git_pr_event"},"steps":[{"id":"c1","kind":"condition","on_false":"stop","filter":{"pr_event":{"eq":"merged"}}},{"id":"a1","kind":"action","type":"issue.set_fields","on_error":"stop","params":{"status":"{{param.status}}"}}],"layout":null}'::jsonb, '{"type": "object", "additionalProperties": false, "properties": {"status": {"type": "string"}}}'::jsonb, 'free', 70),
  ('parent_done_when_children_done', '{"en": "Parent done when children are done"}'::jsonb, '{"en": "Complete the parent issue when its last child is done."}'::jsonb, 'hygiene', '{"v":1,"trigger":{"type":"issue_status_changed"},"steps":[{"id":"a1","kind":"action","type":"issue.cascade","on_error":"stop","params":{"mode":"parent_done_when_children_done"}}],"layout":null}'::jsonb, NULL, 'free', 80);

ALTER TABLE rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE rules FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON rules USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE rule_scope_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE rule_scope_items FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON rule_scope_items USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE rule_references ENABLE ROW LEVEL SECURITY;
ALTER TABLE rule_references FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON rule_references USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE rule_schedules ENABLE ROW LEVEL SECURITY;
ALTER TABLE rule_schedules FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON rule_schedules USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE rule_delays ENABLE ROW LEVEL SECURITY;
ALTER TABLE rule_delays FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON rule_delays USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE rule_chain_visits ENABLE ROW LEVEL SECURITY;
ALTER TABLE rule_chain_visits FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON rule_chain_visits USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE rule_stats_daily ENABLE ROW LEVEL SECURITY;
ALTER TABLE rule_stats_daily FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON rule_stats_daily USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE OR REPLACE FUNCTION set_updated_at() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END
$f$;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON rules FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON rule_delays FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON rules, rule_scope_items, rule_references, rule_schedules, rule_delays, rule_chain_visits, rule_stats_daily, rule_templates, gate_types FROM PUBLIC;
REVOKE ALL ON FUNCTION set_updated_at() FROM PUBLIC;

GRANT SELECT, INSERT, DELETE ON rules, rule_scope_items, rule_references, rule_schedules, rule_delays, rule_chain_visits, rule_stats_daily TO draqen_app;
GRANT SELECT ON rule_templates, gate_types TO draqen_app;
GRANT UPDATE (name, description, kind, managed_by_type, managed_by_id, is_enabled, pause_reason, paused_at, trigger_type, definition, definition_schema, definition_hash, config_version_id, published_version_no, has_draft, sort_key, stop_processing, run_as_type, run_as_role_id, owner_id, owner_lost_at, max_chain_depth, allow_rule_origin_events, consecutive_failures, auto_disable_after, debug_until, last_run_at, last_run_status, is_template, template_key, step_count, action_count, version, deleted_at, updated_at) ON rules TO draqen_app;
GRANT UPDATE (kind, cron, timezone, interval_s, relative, next_fire_at, last_tick_at, claimed_by, claimed_until) ON rule_schedules TO draqen_app;
GRANT UPDATE (rule_version_no, resume_path, context, recheck, resume_at, state, claimed_by, claimed_until, fired_at, cancel_reason, external_schedule_id, updated_at) ON rule_delays TO draqen_app;
GRANT UPDATE (runs, errors, blocked, actions, total_ms) ON rule_stats_daily TO draqen_app;
