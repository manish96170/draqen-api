-- +module: kb
-- +phase: expand
-- Owner: F13 module (kb), written by F10 (F10-92, data-model 04 section 19 step 18). kb_feedback (14.8), kb_search_log (14.9, PARTITION BY RANGE (created_at), monthly, retention 180 days),
-- kb_deflections (14.10), kb_article_stats_daily and kb_daily_stats (14.11). kb_search_log follows rule H of the base migrations note (parent, DEFAULT partition with guards, registry and gate
-- rows; the U67 creator makes the months); it has no foreign key (article and user ids may outlive the rows). kb_feedback keeps one vote per day per viewer: the unique index uses the UTC date of
-- created_at because the cast created_at::date depends on the session time zone and cannot be indexed. kb_daily_stats has no foreign key by design; both stats tables keep their natural key
-- and get id (gen_random_uuid() default) for the tenant key.
-- kb_deflections.issue_id and article_id are ON DELETE SET NULL of the column (a purged ticket or article keeps its deflection row; the app cannot delete deflections).
-- Grants (draqen_app only): kb_feedback, kb_article_stats_daily and kb_daily_stats SELECT, INSERT, UPDATE and DELETE; kb_deflections SELECT, INSERT and UPDATE; kb_search_log SELECT and INSERT
-- (UPDATE and DELETE revoked by name). RLS: ENABLE, FORCE and ws_isolation on all five tables.
-- +goose Up
CREATE TABLE kb_feedback (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  article_id uuid NOT NULL,
  helpful boolean NOT NULL,
  comment text CHECK (char_length(comment) <= 1000),
  user_id uuid,
  session_hash bytea,
  channel text NOT NULL CHECK (channel IN ('public', 'customer', 'agent')),
  language text,
  article_version_id uuid,
  handled_at timestamptz,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_kb_feedback_article_id FOREIGN KEY (workspace_id, article_id) REFERENCES kb_articles (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_kb_feedback_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_kb_feedback_article_version_id FOREIGN KEY (workspace_id, article_version_id) REFERENCES kb_article_versions (workspace_id, id)
);

CREATE UNIQUE INDEX ux_kb_feedback_daily ON kb_feedback (article_id, coalesce(user_id::text, md5(session_hash)), ((created_at AT TIME ZONE 'UTC')::date));
CREATE INDEX ix_kb_feedback_article ON kb_feedback (workspace_id, article_id, created_at DESC);
CREATE INDEX ix_kb_feedback_triage ON kb_feedback (workspace_id, helpful, handled_at) WHERE helpful = false AND comment IS NOT NULL;
CREATE INDEX ix_kb_feedback_article_version_id ON kb_feedback (workspace_id, article_version_id) WHERE article_version_id IS NOT NULL;
CREATE INDEX ix_kb_feedback_user_id ON kb_feedback (workspace_id, user_id) WHERE user_id IS NOT NULL;

CREATE TABLE kb_search_log (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  query text NOT NULL CHECK (char_length(query) <= 200),
  normalized_query text NOT NULL,
  language text,
  channel text NOT NULL CHECK (channel IN ('public', 'customer', 'agent', 'deflection')),
  result_count int NOT NULL,
  clicked_article_id uuid,
  user_id uuid,
  session_hash bytea,
  PRIMARY KEY (created_at, id),
  UNIQUE (workspace_id, id, created_at),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE
) PARTITION BY RANGE (created_at);
CREATE INDEX ix_kb_search_log_recent ON kb_search_log (workspace_id, created_at DESC);
CREATE INDEX ix_kb_search_log_gaps ON kb_search_log (workspace_id, normalized_query, created_at) WHERE result_count = 0;

CREATE TABLE kb_search_log_default PARTITION OF kb_search_log DEFAULT;
INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to) VALUES ('kb_search_log_default', 'kb_search_log', 'S', '-infinity', 'infinity');
INSERT INTO partition_gate (parent_table, default_rows) VALUES ('kb_search_log', 0);
SET LOCAL ROLE draqen_definer;
GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO SESSION_USER;
RESET ROLE;
CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON kb_search_log_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('kb_search_log');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON kb_search_log_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('kb_search_log');
SET LOCAL ROLE draqen_definer;
REVOKE EXECUTE ON FUNCTION ops.partition_default_guard() FROM SESSION_USER;
RESET ROLE;
ALTER TABLE kb_search_log_default ENABLE ROW LEVEL SECURITY;
ALTER TABLE kb_search_log_default FORCE ROW LEVEL SECURITY;

CREATE TABLE kb_deflections (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  session_hash bytea,
  user_id uuid,
  suggested_article_ids uuid[] NOT NULL,
  shown_at timestamptz NOT NULL DEFAULT now(),
  outcome text NOT NULL DEFAULT 'shown' CHECK (outcome IN ('shown', 'solved', 'ticket_created', 'abandoned')),
  article_id uuid,
  issue_id uuid,
  query_text text CHECK (char_length(query_text) <= 200),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_kb_deflections_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_kb_deflections_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE SET NULL (issue_id),
  CONSTRAINT fk_kb_deflections_article_id FOREIGN KEY (workspace_id, article_id) REFERENCES kb_articles (workspace_id, id) ON DELETE SET NULL (article_id)
);

CREATE INDEX ix_kb_deflections_recent ON kb_deflections (workspace_id, created_at DESC);
CREATE INDEX ix_kb_deflections_outcome ON kb_deflections (workspace_id, outcome, created_at);
CREATE INDEX ix_kb_deflections_article_id ON kb_deflections (workspace_id, article_id) WHERE article_id IS NOT NULL;
CREATE INDEX ix_kb_deflections_issue_id ON kb_deflections (workspace_id, issue_id) WHERE issue_id IS NOT NULL;
CREATE INDEX ix_kb_deflections_user_id ON kb_deflections (workspace_id, user_id) WHERE user_id IS NOT NULL;

CREATE TABLE kb_article_stats_daily (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  article_id uuid NOT NULL,
  stat_date date NOT NULL,
  channel text NOT NULL CHECK (channel IN ('public', 'customer', 'agent')),
  views int NOT NULL DEFAULT 0,
  unique_viewers int NOT NULL DEFAULT 0,
  helpful_yes int NOT NULL DEFAULT 0,
  helpful_no int NOT NULL DEFAULT 0,
  search_clicks int NOT NULL DEFAULT 0,
  deflected int NOT NULL DEFAULT 0,
  inserted_in_replies int NOT NULL DEFAULT 0,
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (article_id, stat_date, channel),
  CONSTRAINT fk_kb_article_stats_daily_article_id FOREIGN KEY (workspace_id, article_id) REFERENCES kb_articles (workspace_id, id) ON DELETE CASCADE
);

CREATE INDEX ix_kb_article_stats_daily_date ON kb_article_stats_daily (workspace_id, stat_date);
CREATE INDEX ix_kb_article_stats_daily_article ON kb_article_stats_daily (workspace_id, article_id, stat_date);

CREATE TABLE kb_daily_stats (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  stat_date date NOT NULL,
  language text NOT NULL,
  channel text NOT NULL CHECK (channel IN ('public', 'customer', 'agent', 'deflection')),
  searches int NOT NULL DEFAULT 0,
  searches_no_result int NOT NULL DEFAULT 0,
  suggestions_shown int NOT NULL DEFAULT 0,
  deflected int NOT NULL DEFAULT 0,
  tickets_after_suggestion int NOT NULL DEFAULT 0,
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (workspace_id, stat_date, language, channel)
);

CREATE INDEX ix_kb_daily_stats_date ON kb_daily_stats (workspace_id, stat_date);

ALTER TABLE kb_feedback ENABLE ROW LEVEL SECURITY;
ALTER TABLE kb_feedback FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON kb_feedback USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE kb_search_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE kb_search_log FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON kb_search_log USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE kb_deflections ENABLE ROW LEVEL SECURITY;
ALTER TABLE kb_deflections FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON kb_deflections USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE kb_article_stats_daily ENABLE ROW LEVEL SECURITY;
ALTER TABLE kb_article_stats_daily FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON kb_article_stats_daily USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE kb_daily_stats ENABLE ROW LEVEL SECURITY;
ALTER TABLE kb_daily_stats FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON kb_daily_stats USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

REVOKE ALL ON kb_feedback, kb_search_log, kb_search_log_default, kb_deflections, kb_article_stats_daily, kb_daily_stats FROM PUBLIC;

GRANT SELECT, INSERT, UPDATE, DELETE ON kb_feedback, kb_article_stats_daily, kb_daily_stats TO draqen_app;

GRANT SELECT, INSERT, UPDATE ON kb_deflections TO draqen_app;

GRANT SELECT, INSERT ON kb_search_log, kb_search_log_default TO draqen_app;

REVOKE UPDATE, DELETE ON kb_search_log, kb_search_log_default FROM draqen_app;
REVOKE DELETE ON kb_deflections FROM draqen_app;
