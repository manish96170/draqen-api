-- +module: platform
-- +phase: expand
-- Owner: F00 (U67 follow-up). The DEFAULT partitions created after 20260101000820 carry no guard: integration_event_receipts_default (20261210020100),
-- rule_runs_default and rule_run_actions_default (20261210020300). A row routed to one of them would not flip partition_gate, so the writer gate and the
-- tick-partitions alert would never see it. This file gives each the two triggers and the partition_gate row the first five have (see 20260101000820 for the
-- semantics: row count, TRUNCATE reset, no refusal of the write).
--  * The counter starts from what the catalog can prove, as in 20260101000820: an empty heap starts at 0, any page starts blocked (live-tuple statistic or 1).
--  * CREATE TRIGGER needs EXECUTE on the function, and the function is executable by draqen_definer only (its owner). The migration role may SET ROLE
--    draqen_definer (never inherits it), so the owner lends EXECUTE to the migration role for the statements and takes it back at the end; the ACL afterwards
--    is the one of 20260101000820 (draqen_definer only, nothing for PUBLIC).
-- +goose Up
INSERT INTO partition_gate (parent_table, default_rows)
SELECT 'integration_event_receipts', CASE WHEN pg_relation_size('public.integration_event_receipts_default'::regclass) = 0 THEN 0 ELSE greatest(pg_stat_get_live_tuples('public.integration_event_receipts_default'::regclass), 1) END
  UNION ALL SELECT 'rule_runs', CASE WHEN pg_relation_size('public.rule_runs_default'::regclass) = 0 THEN 0 ELSE greatest(pg_stat_get_live_tuples('public.rule_runs_default'::regclass), 1) END
  UNION ALL SELECT 'rule_run_actions', CASE WHEN pg_relation_size('public.rule_run_actions_default'::regclass) = 0 THEN 0 ELSE greatest(pg_stat_get_live_tuples('public.rule_run_actions_default'::regclass), 1) END
ON CONFLICT (parent_table) DO NOTHING;

SET LOCAL ROLE draqen_definer;
GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO SESSION_USER;
RESET ROLE;
CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON integration_event_receipts_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('integration_event_receipts');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON integration_event_receipts_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('integration_event_receipts');
CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON rule_runs_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('rule_runs');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON rule_runs_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('rule_runs');
CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON rule_run_actions_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('rule_run_actions');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON rule_run_actions_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('rule_run_actions');
SET LOCAL ROLE draqen_definer;
REVOKE EXECUTE ON FUNCTION ops.partition_default_guard() FROM SESSION_USER;
RESET ROLE;
