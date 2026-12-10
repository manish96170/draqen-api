-- +module: config
-- +phase: expand
-- Owner: F03 (F03-37, data-model 03 section 12 step 12). user_prefs (3.34) and ui_string_overrides (3.35).
-- Both have a natural key and no id: surrogate id with a gen_random_uuid() default, never read, for UNIQUE (workspace_id, id).
-- user_prefs.user_id is a member of the workspace: composite foreign key (workspace_id, user_id) to workspace_members (identity). ui_language and translate_to reference languages.
-- default_home_ref_id is polymorphic (team, dashboard, saved view) and has no foreign key (3.34); the CHECK ties it to those three values of default_home.
-- ui_string_overrides is internal: tenants may read their own rows (RLS tenant for SELECT), nothing but the instance-admin database role may write. That role (draqen_instance) is
-- a cluster object of lane A and does not exist yet (the same OPEN item as the instance tables of F02-48), so the table has no write grant for any runtime role.
-- Grants (draqen_app only): preferences are read, created, edited and deleted (member removal); overrides are read.
-- +goose Up
CREATE TABLE user_prefs (
  workspace_id uuid NOT NULL,
  user_id uuid NOT NULL,
  theme text,
  custom_theme jsonb,
  density text,
  font_size text,
  ui_language text,
  timezone text,
  date_format text,
  time_format text,
  number_format text,
  first_weekday smallint,
  pointer_cursor boolean,
  underline_links boolean,
  reduce_motion boolean,
  high_contrast boolean,
  larger_targets boolean,
  focus_ring text,
  disable_single_key_shortcuts boolean,
  shortcut_overrides jsonb NOT NULL DEFAULT '{}',
  default_home text,
  default_home_ref_id uuid,
  auto_assign_on_create boolean,
  auto_assign_on_start boolean,
  comment_submit_key text,
  emoji_conversion boolean,
  open_links_same_tab boolean,
  remember_last_type_team boolean,
  default_issue_layout text,
  translate_mode text,
  translate_to text,
  show_original boolean,
  shell_layout jsonb NOT NULL DEFAULT '{}',
  home_layout jsonb NOT NULL DEFAULT '{}',
  my_issues_state jsonb NOT NULL DEFAULT '{}',
  version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (workspace_id, user_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_user_prefs_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_user_prefs_ui_language FOREIGN KEY (ui_language) REFERENCES languages (code),
  CONSTRAINT fk_user_prefs_translate_to FOREIGN KEY (translate_to) REFERENCES languages (code),
  CHECK (theme IS NULL OR theme IN ('light', 'dark', 'system', 'host')),
  CHECK (density IS NULL OR density IN ('compact', 'comfortable')),
  CHECK (font_size IS NULL OR font_size IN ('small', 'medium', 'large')),
  CHECK (first_weekday IS NULL OR first_weekday BETWEEN 0 AND 6),
  CHECK (focus_ring IS NULL OR focus_ring IN ('default', 'strong')),
  CHECK (default_home IS NULL OR default_home IN ('inbox', 'my_issues', 'home', 'team', 'dashboard', 'saved_view', 'my_tickets')),
  CHECK (coalesce(default_home IN ('team', 'dashboard', 'saved_view'), false) = (default_home_ref_id IS NOT NULL)),
  CHECK (comment_submit_key IS NULL OR comment_submit_key IN ('enter', 'mod_enter')),
  CHECK (default_issue_layout IS NULL OR default_issue_layout IN ('list', 'board', 'timeline', 'table')),
  CHECK (translate_mode IS NULL OR translate_mode IN ('off', 'on_demand', 'auto'))
);

CREATE TABLE ui_string_overrides (
  workspace_id uuid NOT NULL,
  key text NOT NULL,
  language text NOT NULL,
  value text NOT NULL,
  reason text,
  created_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (workspace_id, key, language),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_ui_string_overrides_language FOREIGN KEY (language) REFERENCES languages (code),
  CHECK (char_length(value) <= 500)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON user_prefs FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON user_prefs, ui_string_overrides FROM PUBLIC;
GRANT SELECT ON user_prefs TO draqen_app;
GRANT INSERT ON user_prefs TO draqen_app;
GRANT UPDATE (theme, custom_theme, density, font_size, ui_language, timezone, date_format, time_format, number_format, first_weekday, pointer_cursor, underline_links, reduce_motion, high_contrast, larger_targets, focus_ring, disable_single_key_shortcuts, shortcut_overrides, default_home, default_home_ref_id, auto_assign_on_create, auto_assign_on_start, comment_submit_key, emoji_conversion, open_links_same_tab, remember_last_type_team, default_issue_layout, translate_mode, translate_to, show_original, shell_layout, home_layout, my_issues_state, version, updated_at) ON user_prefs TO draqen_app;
GRANT DELETE ON user_prefs TO draqen_app;
GRANT SELECT ON ui_string_overrides TO draqen_app;
