-- +module: platform
-- +phase: expand
-- Owner: F00 (U80, closes U12 M02). Tables of data-model 06 9.2, 9.3, 9.5, 9.6, 9.7, 12.2, 12.2a and the functions ops.next_sync_id and audit.write.
-- Grants, ownership by draqen_definer and the system-role policies belong to the roles migration (DEC-1): those roles do not exist yet.
-- The log tables are plain tables here: the partition machinery (partition_registry, U67) is not on main, and Postgres refuses UNIQUE (workspace_id, id)
-- on a partitioned table, which migrationlint requires. Primary keys keep the partition key so a later conversion needs no key change.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS ops;
CREATE SCHEMA IF NOT EXISTS audit;

CREATE TABLE workspace_sync (
  workspace_id uuid PRIMARY KEY,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  last_sync_id bigint NOT NULL DEFAULT 0 CHECK (last_sync_id >= 0),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id)
) WITH (fillfactor = 50, autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 200);

CREATE TABLE outbox (
  id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  workspace_id uuid,
  sync_id bigint,
  seq int NOT NULL CHECK (seq >= 0),
  type text NOT NULL,
  entity_type text NOT NULL,
  entity_id uuid NOT NULL,
  ordering_key text NOT NULL,
  topics text[] NOT NULL,
  envelope jsonb NOT NULL,
  payload_ref text,
  idempotency_key text NOT NULL CHECK (char_length(idempotency_key) BETWEEN 1 AND 200),
  relayed_at timestamptz,
  attempts smallint NOT NULL DEFAULT 0,
  next_attempt_at timestamptz,
  PRIMARY KEY (id, created_at),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, idempotency_key, created_at)
);
CREATE INDEX ix_outbox_relay ON outbox (workspace_id, sync_id, seq, created_at) WHERE relayed_at IS NULL;
CREATE INDEX ix_outbox_entity ON outbox (workspace_id, entity_type, entity_id, sync_id);
CREATE INDEX ix_outbox_erasure ON outbox (workspace_id, entity_id, created_at);

CREATE TABLE outbox_relay_state (
  relay_name text PRIMARY KEY,
  topics text[] NOT NULL,
  leader_id text,
  lease_until timestamptz,
  last_relayed_at timestamptz,
  last_relayed_ref jsonb,
  lag_seconds int NOT NULL DEFAULT 0,
  paused boolean NOT NULL DEFAULT false
);

CREATE TABLE change_log (
  workspace_id uuid NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  sync_id bigint NOT NULL,
  seq int NOT NULL CHECK (seq >= 0),
  entity_type text NOT NULL,
  entity_id uuid NOT NULL,
  action text NOT NULL CHECK (action IN ('create', 'update', 'remove', 'revoke')),
  scope jsonb NOT NULL,
  audience jsonb NOT NULL,
  security_level_id uuid,
  channels text[] NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, sync_id, seq, created_at),
  UNIQUE (workspace_id, id)
);
CREATE INDEX ix_change_log_tail ON change_log (workspace_id, sync_id, seq);
CREATE INDEX ix_change_log_entity ON change_log (workspace_id, entity_type, entity_id, sync_id DESC);

CREATE TABLE consumer_inbox (
  consumer text NOT NULL,
  event_id uuid NOT NULL,
  workspace_id uuid,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  processed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (consumer, event_id, processed_at),
  UNIQUE (workspace_id, id)
);

CREATE TABLE audit_log (
  id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  workspace_id uuid NOT NULL,
  workspace_seq bigint,
  prev_hash bytea,
  row_hash bytea,
  payload_hash bytea NOT NULL,
  sealed_at timestamptz,
  actor_type text NOT NULL CHECK (actor_type IN ('user', 'api_key', 'app', 'rule', 'loop', 'integration', 'sync', 'import', 'system', 'share_link', 'anonymous')),
  actor_id uuid,
  on_behalf_of_user_id uuid,
  session_id uuid,
  elevation_id uuid,
  action text NOT NULL,
  level text NOT NULL DEFAULT 'log' CHECK (level IN ('log', 'security')),
  category text NOT NULL CHECK (category IN ('config', 'security', 'access', 'data', 'integration', 'billing')),
  target_type text,
  target_id uuid,
  outcome text NOT NULL DEFAULT 'success' CHECK (outcome IN ('success', 'denied', 'failure')),
  request_id text,
  metadata jsonb NOT NULL DEFAULT '{}',
  PRIMARY KEY (id, created_at),
  UNIQUE (workspace_id, id)
);
CREATE INDEX ix_audit_log_list ON audit_log (workspace_id, created_at DESC, id DESC);
CREATE INDEX ix_audit_log_actor ON audit_log (workspace_id, actor_id, created_at DESC);
CREATE INDEX ix_audit_log_action ON audit_log (workspace_id, action, created_at DESC);
CREATE INDEX ix_audit_log_target ON audit_log (workspace_id, target_type, target_id, created_at DESC);
CREATE INDEX ix_audit_log_security ON audit_log (workspace_id, level, created_at DESC) WHERE level = 'security';
CREATE INDEX ix_audit_log_seq ON audit_log (workspace_id, workspace_seq) WHERE workspace_seq IS NOT NULL;
CREATE INDEX ix_audit_log_unsealed ON audit_log (workspace_id, created_at) WHERE sealed_at IS NULL;

CREATE TABLE audit_payloads (
  id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  workspace_id uuid NOT NULL,
  actor_label text,
  target_label text,
  ip inet,
  user_agent text CHECK (char_length(user_agent) <= 256),
  before jsonb,
  after jsonb,
  erased_at timestamptz,
  PRIMARY KEY (id, created_at),
  UNIQUE (workspace_id, id)
);
CREATE INDEX ix_audit_payloads_ip ON audit_payloads (workspace_id, ip, created_at DESC) WHERE ip IS NOT NULL;

ALTER TABLE workspace_sync ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_sync FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON workspace_sync USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE outbox ENABLE ROW LEVEL SECURITY;
ALTER TABLE outbox FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON outbox USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE change_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE change_log FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON change_log USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE consumer_inbox ENABLE ROW LEVEL SECURITY;
ALTER TABLE consumer_inbox FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON consumer_inbox USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE audit_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_log FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON audit_log USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE audit_payloads ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_payloads FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON audit_payloads USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

REVOKE ALL ON workspace_sync, outbox, outbox_relay_state, change_log, consumer_inbox, audit_log, audit_payloads FROM PUBLIC;

CREATE FUNCTION ops.next_sync_id(n int DEFAULT 1) RETURNS bigint LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, public AS $f$
  INSERT INTO public.workspace_sync (workspace_id, last_sync_id)
  VALUES (nullif(current_setting('app.workspace_id', true), '')::uuid, n)
  ON CONFLICT (workspace_id) DO UPDATE SET last_sync_id = workspace_sync.last_sync_id + n, updated_at = now()
  RETURNING last_sync_id
$f$;

CREATE FUNCTION audit.write(p_action text, p_level text, p_outcome text, p_target_type text, p_target_id uuid, p_meta jsonb) RETURNS void
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, public AS $f$
DECLARE
  v_id uuid := gen_random_uuid();
  v_now timestamptz := now();
  v_ws uuid := nullif(current_setting('app.workspace_id', true), '')::uuid;
BEGIN
  IF v_ws IS NULL THEN
    RAISE EXCEPTION 'audit.write: no workspace in the transaction' USING ERRCODE = '42501';
  END IF;
  INSERT INTO public.audit_payloads (id, created_at, workspace_id) VALUES (v_id, v_now, v_ws);
  INSERT INTO public.audit_log (id, created_at, workspace_id, payload_hash, actor_type, actor_id, action, level, category, target_type, target_id, outcome, metadata)
  VALUES (v_id, v_now, v_ws,
    sha256(convert_to(jsonb_build_object('id', v_id, 'created_at', v_now, 'workspace_id', v_ws)::text, 'UTF8')),
    coalesce(nullif(current_setting('app.actor_type', true), ''), 'anonymous'), nullif(current_setting('app.user_id', true), '')::uuid,
    p_action, coalesce(p_level, 'log'), coalesce(p_meta ->> 'category', CASE WHEN p_level = 'security' THEN 'security' ELSE 'config' END),
    p_target_type, p_target_id, coalesce(p_outcome, 'success'), coalesce(p_meta, '{}'::jsonb));
END
$f$;

CREATE FUNCTION audit.guard_immutable() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF TG_OP = 'UPDATE' THEN
    IF OLD.workspace_seq IS NULL AND OLD.prev_hash IS NULL AND OLD.row_hash IS NULL AND OLD.sealed_at IS NULL
       AND ROW(NEW.id, NEW.created_at, NEW.workspace_id, NEW.payload_hash, NEW.actor_type, NEW.actor_id, NEW.on_behalf_of_user_id, NEW.session_id, NEW.elevation_id, NEW.action, NEW.level, NEW.category, NEW.target_type, NEW.target_id, NEW.outcome, NEW.request_id, NEW.metadata)
          IS NOT DISTINCT FROM ROW(OLD.id, OLD.created_at, OLD.workspace_id, OLD.payload_hash, OLD.actor_type, OLD.actor_id, OLD.on_behalf_of_user_id, OLD.session_id, OLD.elevation_id, OLD.action, OLD.level, OLD.category, OLD.target_type, OLD.target_id, OLD.outcome, OLD.request_id, OLD.metadata) THEN
      RETURN NEW;
    END IF;
  END IF;
  RAISE EXCEPTION 'audit_log is append-only (only the sealer may set the chain columns)' USING ERRCODE = '42501';
END
$f$;

CREATE TRIGGER audit_log_immutable BEFORE UPDATE OR DELETE ON audit_log FOR EACH ROW EXECUTE FUNCTION audit.guard_immutable();
CREATE TRIGGER audit_log_no_truncate BEFORE TRUNCATE ON audit_log FOR EACH STATEMENT EXECUTE FUNCTION audit.guard_immutable();

REVOKE ALL ON FUNCTION ops.next_sync_id(int), audit.write(text, text, text, text, uuid, jsonb), audit.guard_immutable() FROM PUBLIC;
REVOKE ALL ON SCHEMA ops, audit FROM PUBLIC;

-- +goose Down
SELECT 1;
