-- +module: platform
-- +phase: expand
-- Owner: F00 (U64, async audit sealer and verifier; data-model 06 12.1, 12.2, 12.3). Adds the two tables the sealer and the anchor writer need and the
-- column privileges they need. audit.write (merged) stays the only writer of audit_log and audit_payloads; the only UPDATE of audit_log is the NULL to
-- value transition of audit.guard_immutable (merged, unchanged).
--  * audit_chain_heads: written only by the sealer (draqen_system). Tenants have no privilege on it.
--  * audit_anchors: written by the anchor job (draqen_system), readable by tenants through RLS (audit.verify). The row is immutable except the status
--    transition and the object-store receipt (audit.guard_anchor). prev_anchor_hash is added to the 12.3 table so a body can be rebuilt byte for byte.
--  * the sealer must read the inputs of row_hash (06 12.2): the system role had only the four chain columns; it gets the other opaque columns of audit_log
--    (ids, enums, payload_hash, metadata that audit.check_metadata limits to ids and enums). It gets nothing on audit_payloads, which holds the personal data.
--    session_id, elevation_id and request_id are not part of row_hash by the spec text and are not granted.
-- Partitions are named like migration 500 (the bootstrap partitions); U67 must grant every later partition the same columns.
-- +goose Up
CREATE TABLE audit_chain_heads (
  workspace_id uuid PRIMARY KEY,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  last_seq bigint NOT NULL CHECK (last_seq >= 0),
  last_hash bytea NOT NULL CHECK (octet_length(last_hash) = 32),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id)
);

CREATE TABLE audit_anchors (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  anchored_at timestamptz NOT NULL,
  seq_from bigint NOT NULL CHECK (seq_from >= 1),
  seq_to bigint NOT NULL,
  root_hash bytea NOT NULL CHECK (octet_length(root_hash) = 32),
  row_count bigint NOT NULL,
  prev_anchor_hash bytea CHECK (prev_anchor_hash IS NULL OR octet_length(prev_anchor_hash) = 32),
  s3_bucket text NOT NULL,
  s3_key text NOT NULL,
  s3_version_id text,
  object_lock_until timestamptz,
  status text NOT NULL CHECK (status IN ('pending', 'written', 'failed')),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, seq_to),
  UNIQUE (workspace_id, s3_key),
  CHECK (seq_to >= seq_from AND row_count = seq_to - seq_from + 1)
);
CREATE INDEX ix_audit_anchors_ws ON audit_anchors (workspace_id, anchored_at DESC);

ALTER TABLE audit_chain_heads ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_chain_heads FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON audit_chain_heads USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE POLICY system_head_read ON audit_chain_heads FOR SELECT TO draqen_system USING (true);
CREATE POLICY system_head_insert ON audit_chain_heads FOR INSERT TO draqen_system WITH CHECK (true);
CREATE POLICY system_head_write ON audit_chain_heads FOR UPDATE TO draqen_system USING (true) WITH CHECK (true);

ALTER TABLE audit_anchors ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_anchors FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON audit_anchors USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE POLICY system_anchor_read ON audit_anchors FOR SELECT TO draqen_system USING (true);
CREATE POLICY system_anchor_insert ON audit_anchors FOR INSERT TO draqen_system WITH CHECK (true);
CREATE POLICY system_anchor_write ON audit_anchors FOR UPDATE TO draqen_system USING (true) WITH CHECK (true);

-- an anchor is evidence: once inserted only its status and its object-store receipt may change, a written anchor never changes, nothing is deleted
CREATE FUNCTION audit.guard_anchor() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF TG_OP = 'UPDATE' AND OLD.status <> 'written' AND NEW.status IN ('pending', 'written', 'failed')
     AND ROW(NEW.id, NEW.workspace_id, NEW.anchored_at, NEW.seq_from, NEW.seq_to, NEW.root_hash, NEW.row_count, NEW.prev_anchor_hash, NEW.s3_bucket, NEW.s3_key)
       IS NOT DISTINCT FROM ROW(OLD.id, OLD.workspace_id, OLD.anchored_at, OLD.seq_from, OLD.seq_to, OLD.root_hash, OLD.row_count, OLD.prev_anchor_hash, OLD.s3_bucket, OLD.s3_key) THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'audit_anchors is append-only (only a pending or failed anchor may change status and receipt)' USING ERRCODE = '42501';
END
$f$;
CREATE TRIGGER audit_anchors_immutable BEFORE UPDATE OR DELETE ON audit_anchors FOR EACH ROW EXECUTE FUNCTION audit.guard_anchor();
CREATE TRIGGER audit_anchors_no_truncate BEFORE TRUNCATE ON audit_anchors FOR EACH STATEMENT EXECUTE FUNCTION audit.guard_anchor();
REVOKE ALL ON FUNCTION audit.guard_anchor() FROM PUBLIC;

REVOKE ALL ON audit_chain_heads, audit_anchors FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE (last_seq, last_hash, updated_at) ON audit_chain_heads TO draqen_system;
GRANT SELECT, INSERT (id, workspace_id, anchored_at, seq_from, seq_to, root_hash, row_count, prev_anchor_hash, s3_bucket, s3_key, status),
  UPDATE (status, s3_version_id, object_lock_until) ON audit_anchors TO draqen_system;
GRANT SELECT ON audit_anchors TO draqen_app;

-- the inputs of row_hash that the system role could not read yet (workspace_seq and the hashes it already reads)
GRANT SELECT (payload_hash, actor_type, actor_id, on_behalf_of_user_id, action, level, category, target_type, target_id, outcome, metadata)
  ON audit_log, audit_log_default, audit_log_2026_11, audit_log_2026_12, audit_log_2027_01, audit_log_2027_02 TO draqen_system;

-- the registry rows of the two ticks of internal/platform/audit (Ticks): the hourly sealer and the nightly catch-up of 06 12.1. The kinds are
-- scheduler ticks, run inline in the leader; nothing enqueues a job of these kinds.
INSERT INTO job_kinds (key, queue, owner_domain, cadence, schedule_class, run_mode, max_attempts, timeout_s, supports_dry_run, description) VALUES
  ('system.audit_seal', 'jobs-maintenance', '06', 'hourly', 'T', 'inline', 5, 960, false, 'audit.seal: per workspace with unsealed audit rows, assign workspace_seq, prev_hash, row_hash and sealed_at in batches of 5,000 (draqen_system), then write the anchors'),
  ('system.audit_seal_catchup', 'jobs-maintenance', '06', 'nightly', 'T', 'inline', 5, 960, false, 'audit.seal nightly catch-up: the same with ten times the batches per workspace');
