-- +module: planning
-- +phase: expand
-- Owner: F10 (F10-92, data-model 04 section 19 step 7, 14a). planning_events: the append-only history of the planning entities, PARTITION BY RANGE (created_at), monthly, retention class L.
-- Rule H of the base migrations note: this file creates the parent, its DEFAULT partition (ENABLE and FORCE RLS), registers the DEFAULT partition in partition_registry, adds the
-- partition_gate row and attaches the two default-guard triggers (lend-and-take-back of EXECUTE, as issue_events); no month is written into the file, the U67 creator makes them.
-- Keys: PRIMARY KEY (created_at, id) as documented; UNIQUE (workspace_id, id, created_at) is the tenant key. No foreign key (events outlive the rows they describe). sync_id has no default:
-- the writer passes the value allocated by ops.next_sync_id in the same transaction.
-- Grants (draqen_app only): SELECT and INSERT; UPDATE and DELETE are revoked by name (immutable, only the partition job detaches a partition). The restrictive guard is in the rls file.
-- +goose Up
CREATE TABLE planning_events (
  id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  workspace_id uuid NOT NULL,
  entity_kind text NOT NULL CHECK (entity_kind IN ('project', 'milestone', 'project_update', 'initiative', 'initiative_update', 'cycle', 'release', 'document', 'kb_article', 'kb_category', 'view', 'dashboard')),
  entity_id uuid NOT NULL,
  event_type text NOT NULL,
  actor_type text NOT NULL CHECK (actor_type IN ('user', 'api_key', 'app', 'rule', 'loop', 'integration', 'sync', 'import', 'system', 'share_link')),
  actor_id uuid,
  change_group_id uuid NOT NULL,
  sync_id bigint NOT NULL,
  visibility text NOT NULL DEFAULT 'internal' CHECK (visibility IN ('internal', 'customer')),
  payload jsonb NOT NULL,
  PRIMARY KEY (created_at, id),
  UNIQUE (workspace_id, id, created_at),
  CHECK (pg_column_size(payload) < 16384)
) PARTITION BY RANGE (created_at);
CREATE INDEX ix_planning_events_entity ON planning_events (workspace_id, entity_kind, entity_id, created_at DESC, id DESC);
CREATE INDEX ix_planning_events_sync ON planning_events (workspace_id, sync_id);
CREATE INDEX ix_planning_events_type ON planning_events (workspace_id, event_type, created_at DESC);

CREATE TABLE planning_events_default PARTITION OF planning_events DEFAULT;
INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to) VALUES ('planning_events_default', 'planning_events', 'L', '-infinity', 'infinity');
INSERT INTO partition_gate (parent_table, default_rows) VALUES ('planning_events', 0);
SET LOCAL ROLE draqen_definer;
GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO SESSION_USER;
RESET ROLE;
CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON planning_events_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('planning_events');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON planning_events_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('planning_events');
SET LOCAL ROLE draqen_definer;
REVOKE EXECUTE ON FUNCTION ops.partition_default_guard() FROM SESSION_USER;
RESET ROLE;
ALTER TABLE planning_events_default ENABLE ROW LEVEL SECURITY;
ALTER TABLE planning_events_default FORCE ROW LEVEL SECURITY;

REVOKE ALL ON planning_events, planning_events_default FROM PUBLIC;
GRANT SELECT, INSERT ON planning_events, planning_events_default TO draqen_app;
REVOKE UPDATE, DELETE ON planning_events, planning_events_default FROM draqen_app;
