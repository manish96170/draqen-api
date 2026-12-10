-- +module: analytics
-- +phase: expand
-- Owner: F23 module (analytics), written by F10 (F10-92, data-model 04 section 19 step 12). The reporting schema: one plain view per rollup table (all columns, no issue text), the surface of
-- the BI role draqen_reporting. The views belong to the migration role; FORCE ROW LEVEL SECURITY applies to the table owner, so a connection without app.workspace_id sees no row, and a BI
-- credential reaches one workspace only through the setting its own role carries (bi_credentials, F23). draqen_reporting has no privilege on the base tables, only SELECT on these views.
-- The REVOKE of writes from draqen_app on the rollup tables is in the rollup file. Grants: USAGE on schema reporting and SELECT on the views for draqen_reporting.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS reporting;
REVOKE ALL ON SCHEMA reporting FROM PUBLIC;
GRANT USAGE ON SCHEMA reporting TO draqen_reporting;

CREATE VIEW reporting.daily_issue_stats AS SELECT * FROM public.daily_issue_stats;

CREATE VIEW reporting.daily_issue_stats_team AS SELECT * FROM public.daily_issue_stats_team;

CREATE VIEW reporting.daily_issue_stats_by_label AS SELECT * FROM public.daily_issue_stats_by_label;

CREATE VIEW reporting.daily_issue_stats_by_customer AS SELECT * FROM public.daily_issue_stats_by_customer;

CREATE VIEW reporting.sla_stats_daily AS SELECT * FROM public.sla_stats_daily;

CREATE VIEW reporting.daily_time_stats AS SELECT * FROM public.daily_time_stats;

CREATE VIEW reporting.daily_issue_level_counts AS SELECT * FROM public.daily_issue_level_counts;

REVOKE ALL ON reporting.daily_issue_stats, reporting.daily_issue_stats_team, reporting.daily_issue_stats_by_label, reporting.daily_issue_stats_by_customer, reporting.sla_stats_daily, reporting.daily_time_stats, reporting.daily_issue_level_counts FROM PUBLIC;

GRANT SELECT ON reporting.daily_issue_stats, reporting.daily_issue_stats_team, reporting.daily_issue_stats_by_label, reporting.daily_issue_stats_by_customer, reporting.sla_stats_daily, reporting.daily_time_stats, reporting.daily_issue_level_counts TO draqen_reporting;
