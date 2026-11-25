# Statements the relay and the consumers need from the roles migration (U58)

Checked by `CheckRoleContract` (every relay and dispatcher start) and by `roles_conform_test.go`
(`go test -tags 'dbtest rolesconform' -run Conform ./internal/platform/events/eventqueue`, no stand-in, fails while a statement is missing).
Measured against PR #47 head ef37b2a merged into this branch: 8 findings remain (list at the end). Add to `20260101000500_roles_and_grants.sql`
(before the ownership transfers; names follow that file).

```sql
-- 1. Instance-envelope read for consumers of instance events (the system role has no SELECT on outbox.envelope)
CREATE FUNCTION ops.system_outbox_envelope(p_id uuid, p_at timestamptz) RETURNS jsonb LANGUAGE sql STABLE SECURITY DEFINER
  SET search_path = pg_catalog, pg_temp AS $f$ SELECT envelope FROM public.outbox WHERE id = p_id AND created_at = p_at AND workspace_id IS NULL $f$;
REVOKE ALL ON FUNCTION ops.system_outbox_envelope(uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.system_outbox_envelope(uuid, timestamptz) TO draqen_system;
GRANT SELECT (id, created_at, workspace_id, envelope) ON outbox TO draqen_definer;
CREATE POLICY definer_instance_envelope ON outbox FOR SELECT TO draqen_definer USING (workspace_id IS NULL);
ALTER FUNCTION ops.system_outbox_envelope(uuid, timestamptz) OWNER TO draqen_definer;   -- after the grants, like the other definer functions

-- 2. The system role changes instance rows only (the relay marks tenant rows as draqen_app under its workspace context)
DROP POLICY system_relay_write ON outbox;
CREATE POLICY system_relay_write ON outbox FOR UPDATE TO draqen_system USING (workspace_id IS NULL) WITH CHECK (workspace_id IS NULL);
-- alternative that keeps the existing policy: CREATE POLICY system_update_nil_only ON outbox AS RESTRICTIVE FOR UPDATE TO draqen_system
--   USING (workspace_id IS NULL) WITH CHECK (workspace_id IS NULL);

-- 3. The tenant role reads the envelope and marks its own rows, and claims inbox rows (all under ws_isolation)
GRANT SELECT (id, created_at, workspace_id, sync_id, seq, type, ordering_key, topics, relayed_at, attempts, next_attempt_at, envelope) ON outbox TO draqen_app;
GRANT UPDATE (relayed_at, attempts, next_attempt_at) ON outbox TO draqen_app;
GRANT SELECT, INSERT ON consumer_inbox TO draqen_app;
```

Already in #47 and sufficient: the instance alert insert (`GRANT INSERT (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id,
ordering_key, topics, envelope, idempotency_key) ON outbox TO draqen_system` with `WITH CHECK (workspace_id IS NULL AND type = 'system.outbox_lag_alert')`
as a permissive and a restrictive policy); `TestConformSystemRoleInsertsOnlyTheInstanceAlert` passes.

Owner decision (partitions): #47 grants the system role and `draqen_app` the same privileges directly on every outbox and consumer_inbox partition.
The contract refuses that (a direct grant bypasses nothing only while every partition keeps FORCE RLS and the parent's policies). Options:
(a) do not grant partitions (queries go through the parent; recommended, nothing in the relay names a partition); (b) keep the grants and let the
contract assert FORCE RLS and the same policies on each partition. Until decided the contract stays strict (fail closed).

Remaining findings against #47 ef37b2a: definer function missing (2), UPDATE policy not pinned, partition grants (2), app lacks outbox SELECT, outbox
mark UPDATE, consumer_inbox SELECT and INSERT.
