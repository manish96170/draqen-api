-- +module: platform
-- +phase: expand
-- Owner: F00 (U80, closes U12 M02). Tables of data-model 06 9.2, 9.3, 9.5, 9.6, 9.7, 12.2, 12.2a, 14.3 and the functions ops.next_sync_id and audit.write.
-- Grants, ownership by draqen_definer and the system-role policies belong to the roles migration (DEC-1): those roles do not exist yet.
-- outbox, consumer_inbox (daily), change_log, audit_log, audit_payloads (monthly) are range-partitioned by their time key (PART-D, PART-M) with a DEFAULT
-- partition each. Postgres needs the partition key in every unique constraint, so UNIQUE (workspace_id, id) becomes UNIQUE (workspace_id, id, <time key>),
-- the form data-model 06 section 5 uses for rule_runs (the target of child FKs); migrationlint accepts exactly that form on a partitioned table.
-- partition_registry (14.3) is created here because the lint and the retention design need it before the U67 job; U67 creates the later partitions.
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
  UNIQUE (workspace_id, id, created_at),
  UNIQUE (workspace_id, idempotency_key, created_at)
) PARTITION BY RANGE (created_at);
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
  UNIQUE (workspace_id, id, created_at)
) PARTITION BY RANGE (created_at);
CREATE INDEX ix_change_log_tail ON change_log (workspace_id, sync_id, seq);
CREATE INDEX ix_change_log_entity ON change_log (workspace_id, entity_type, entity_id, sync_id DESC);

CREATE TABLE consumer_inbox (
  consumer text NOT NULL,
  event_id uuid NOT NULL,
  workspace_id uuid,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  processed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (consumer, event_id, processed_at),
  UNIQUE (workspace_id, id, processed_at)
) PARTITION BY RANGE (processed_at);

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
  UNIQUE (workspace_id, id, created_at)
) PARTITION BY RANGE (created_at);
CREATE INDEX ix_audit_log_list ON audit_log (workspace_id, created_at DESC, id DESC);
CREATE INDEX ix_audit_log_actor ON audit_log (workspace_id, actor_id, created_at DESC);
CREATE INDEX ix_audit_log_action ON audit_log (workspace_id, action, created_at DESC);
CREATE INDEX ix_audit_log_target ON audit_log (workspace_id, target_type, target_id, created_at DESC);
CREATE INDEX ix_audit_log_security ON audit_log (workspace_id, level, created_at DESC) WHERE level = 'security';
CREATE INDEX ix_audit_log_seq ON audit_log (workspace_id, workspace_seq) WHERE workspace_seq IS NOT NULL;
CREATE INDEX ix_audit_log_unsealed ON audit_log (workspace_id, created_at) WHERE sealed_at IS NULL;
CREATE INDEX ix_audit_log_level ON audit_log (workspace_id, ((metadata ->> 'level_id')::uuid), created_at DESC) WHERE metadata ? 'level_id';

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
  UNIQUE (workspace_id, id, created_at)
) PARTITION BY RANGE (created_at);
CREATE INDEX ix_audit_payloads_ip ON audit_payloads (workspace_id, ip, created_at DESC) WHERE ip IS NOT NULL;
CREATE INDEX ix_audit_payloads_search ON audit_payloads USING gin (to_tsvector('simple', coalesce(actor_label, '') || ' ' || coalesce(target_label, '')));

CREATE TABLE partition_registry (
  partition_name text PRIMARY KEY,
  parent_table text NOT NULL,
  class text NOT NULL CHECK (class IN ('S', 'M', 'L')),
  range_from timestamptz NOT NULL,
  range_to timestamptz NOT NULL,
  state text NOT NULL DEFAULT 'attached' CHECK (state IN ('attached', 'detached', 'archived', 'dropped')),
  row_estimate bigint,
  size_bytes bigint,
  held_rows bigint,
  archive_s3_key text,
  created_at timestamptz NOT NULL DEFAULT now(),
  detached_at timestamptz,
  dropped_at timestamptz
);
REVOKE ALL ON partition_registry FROM PUBLIC;

CREATE TABLE outbox_default PARTITION OF outbox DEFAULT;
CREATE TABLE change_log_default PARTITION OF change_log DEFAULT;
CREATE TABLE consumer_inbox_default PARTITION OF consumer_inbox DEFAULT;
CREATE TABLE audit_log_default PARTITION OF audit_log DEFAULT;
CREATE TABLE audit_payloads_default PARTITION OF audit_payloads DEFAULT;
INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to) VALUES
  ('outbox_default', 'outbox', 'S', '-infinity', 'infinity'),
  ('change_log_default', 'change_log', 'S', '-infinity', 'infinity'),
  ('consumer_inbox_default', 'consumer_inbox', 'S', '-infinity', 'infinity'),
  ('audit_log_default', 'audit_log', 'L', '-infinity', 'infinity'),
  ('audit_payloads_default', 'audit_payloads', 'L', '-infinity', 'infinity');

-- bootstrap partitions: daily 2026-11-22 to 2026-12-23 (PART-D), monthly 2026-11 to 2027-02 (PART-M); the U67 job creates every later one,
-- and rows outside this window land in the DEFAULT partition, which that job's gate reports
CREATE TABLE outbox_2026_11_22 PARTITION OF outbox FOR VALUES FROM ('2026-11-22 00:00:00+00') TO ('2026-11-23 00:00:00+00');
CREATE TABLE outbox_2026_11_23 PARTITION OF outbox FOR VALUES FROM ('2026-11-23 00:00:00+00') TO ('2026-11-24 00:00:00+00');
CREATE TABLE outbox_2026_11_24 PARTITION OF outbox FOR VALUES FROM ('2026-11-24 00:00:00+00') TO ('2026-11-25 00:00:00+00');
CREATE TABLE outbox_2026_11_25 PARTITION OF outbox FOR VALUES FROM ('2026-11-25 00:00:00+00') TO ('2026-11-26 00:00:00+00');
CREATE TABLE outbox_2026_11_26 PARTITION OF outbox FOR VALUES FROM ('2026-11-26 00:00:00+00') TO ('2026-11-27 00:00:00+00');
CREATE TABLE outbox_2026_11_27 PARTITION OF outbox FOR VALUES FROM ('2026-11-27 00:00:00+00') TO ('2026-11-28 00:00:00+00');
CREATE TABLE outbox_2026_11_28 PARTITION OF outbox FOR VALUES FROM ('2026-11-28 00:00:00+00') TO ('2026-11-29 00:00:00+00');
CREATE TABLE outbox_2026_11_29 PARTITION OF outbox FOR VALUES FROM ('2026-11-29 00:00:00+00') TO ('2026-11-30 00:00:00+00');
CREATE TABLE outbox_2026_11_30 PARTITION OF outbox FOR VALUES FROM ('2026-11-30 00:00:00+00') TO ('2026-12-01 00:00:00+00');
CREATE TABLE outbox_2026_12_01 PARTITION OF outbox FOR VALUES FROM ('2026-12-01 00:00:00+00') TO ('2026-12-02 00:00:00+00');
CREATE TABLE outbox_2026_12_02 PARTITION OF outbox FOR VALUES FROM ('2026-12-02 00:00:00+00') TO ('2026-12-03 00:00:00+00');
CREATE TABLE outbox_2026_12_03 PARTITION OF outbox FOR VALUES FROM ('2026-12-03 00:00:00+00') TO ('2026-12-04 00:00:00+00');
CREATE TABLE outbox_2026_12_04 PARTITION OF outbox FOR VALUES FROM ('2026-12-04 00:00:00+00') TO ('2026-12-05 00:00:00+00');
CREATE TABLE outbox_2026_12_05 PARTITION OF outbox FOR VALUES FROM ('2026-12-05 00:00:00+00') TO ('2026-12-06 00:00:00+00');
CREATE TABLE outbox_2026_12_06 PARTITION OF outbox FOR VALUES FROM ('2026-12-06 00:00:00+00') TO ('2026-12-07 00:00:00+00');
CREATE TABLE outbox_2026_12_07 PARTITION OF outbox FOR VALUES FROM ('2026-12-07 00:00:00+00') TO ('2026-12-08 00:00:00+00');
CREATE TABLE outbox_2026_12_08 PARTITION OF outbox FOR VALUES FROM ('2026-12-08 00:00:00+00') TO ('2026-12-09 00:00:00+00');
CREATE TABLE outbox_2026_12_09 PARTITION OF outbox FOR VALUES FROM ('2026-12-09 00:00:00+00') TO ('2026-12-10 00:00:00+00');
CREATE TABLE outbox_2026_12_10 PARTITION OF outbox FOR VALUES FROM ('2026-12-10 00:00:00+00') TO ('2026-12-11 00:00:00+00');
CREATE TABLE outbox_2026_12_11 PARTITION OF outbox FOR VALUES FROM ('2026-12-11 00:00:00+00') TO ('2026-12-12 00:00:00+00');
CREATE TABLE outbox_2026_12_12 PARTITION OF outbox FOR VALUES FROM ('2026-12-12 00:00:00+00') TO ('2026-12-13 00:00:00+00');
CREATE TABLE outbox_2026_12_13 PARTITION OF outbox FOR VALUES FROM ('2026-12-13 00:00:00+00') TO ('2026-12-14 00:00:00+00');
CREATE TABLE outbox_2026_12_14 PARTITION OF outbox FOR VALUES FROM ('2026-12-14 00:00:00+00') TO ('2026-12-15 00:00:00+00');
CREATE TABLE outbox_2026_12_15 PARTITION OF outbox FOR VALUES FROM ('2026-12-15 00:00:00+00') TO ('2026-12-16 00:00:00+00');
CREATE TABLE outbox_2026_12_16 PARTITION OF outbox FOR VALUES FROM ('2026-12-16 00:00:00+00') TO ('2026-12-17 00:00:00+00');
CREATE TABLE outbox_2026_12_17 PARTITION OF outbox FOR VALUES FROM ('2026-12-17 00:00:00+00') TO ('2026-12-18 00:00:00+00');
CREATE TABLE outbox_2026_12_18 PARTITION OF outbox FOR VALUES FROM ('2026-12-18 00:00:00+00') TO ('2026-12-19 00:00:00+00');
CREATE TABLE outbox_2026_12_19 PARTITION OF outbox FOR VALUES FROM ('2026-12-19 00:00:00+00') TO ('2026-12-20 00:00:00+00');
CREATE TABLE outbox_2026_12_20 PARTITION OF outbox FOR VALUES FROM ('2026-12-20 00:00:00+00') TO ('2026-12-21 00:00:00+00');
CREATE TABLE outbox_2026_12_21 PARTITION OF outbox FOR VALUES FROM ('2026-12-21 00:00:00+00') TO ('2026-12-22 00:00:00+00');
CREATE TABLE outbox_2026_12_22 PARTITION OF outbox FOR VALUES FROM ('2026-12-22 00:00:00+00') TO ('2026-12-23 00:00:00+00');
CREATE TABLE outbox_2026_12_23 PARTITION OF outbox FOR VALUES FROM ('2026-12-23 00:00:00+00') TO ('2026-12-24 00:00:00+00');
CREATE TABLE consumer_inbox_2026_11_22 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-11-22 00:00:00+00') TO ('2026-11-23 00:00:00+00');
CREATE TABLE consumer_inbox_2026_11_23 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-11-23 00:00:00+00') TO ('2026-11-24 00:00:00+00');
CREATE TABLE consumer_inbox_2026_11_24 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-11-24 00:00:00+00') TO ('2026-11-25 00:00:00+00');
CREATE TABLE consumer_inbox_2026_11_25 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-11-25 00:00:00+00') TO ('2026-11-26 00:00:00+00');
CREATE TABLE consumer_inbox_2026_11_26 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-11-26 00:00:00+00') TO ('2026-11-27 00:00:00+00');
CREATE TABLE consumer_inbox_2026_11_27 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-11-27 00:00:00+00') TO ('2026-11-28 00:00:00+00');
CREATE TABLE consumer_inbox_2026_11_28 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-11-28 00:00:00+00') TO ('2026-11-29 00:00:00+00');
CREATE TABLE consumer_inbox_2026_11_29 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-11-29 00:00:00+00') TO ('2026-11-30 00:00:00+00');
CREATE TABLE consumer_inbox_2026_11_30 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-11-30 00:00:00+00') TO ('2026-12-01 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_01 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-01 00:00:00+00') TO ('2026-12-02 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_02 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-02 00:00:00+00') TO ('2026-12-03 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_03 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-03 00:00:00+00') TO ('2026-12-04 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_04 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-04 00:00:00+00') TO ('2026-12-05 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_05 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-05 00:00:00+00') TO ('2026-12-06 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_06 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-06 00:00:00+00') TO ('2026-12-07 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_07 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-07 00:00:00+00') TO ('2026-12-08 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_08 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-08 00:00:00+00') TO ('2026-12-09 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_09 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-09 00:00:00+00') TO ('2026-12-10 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_10 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-10 00:00:00+00') TO ('2026-12-11 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_11 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-11 00:00:00+00') TO ('2026-12-12 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_12 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-12 00:00:00+00') TO ('2026-12-13 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_13 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-13 00:00:00+00') TO ('2026-12-14 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_14 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-14 00:00:00+00') TO ('2026-12-15 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_15 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-15 00:00:00+00') TO ('2026-12-16 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_16 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-16 00:00:00+00') TO ('2026-12-17 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_17 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-17 00:00:00+00') TO ('2026-12-18 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_18 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-18 00:00:00+00') TO ('2026-12-19 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_19 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-19 00:00:00+00') TO ('2026-12-20 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_20 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-20 00:00:00+00') TO ('2026-12-21 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_21 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-21 00:00:00+00') TO ('2026-12-22 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_22 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-22 00:00:00+00') TO ('2026-12-23 00:00:00+00');
CREATE TABLE consumer_inbox_2026_12_23 PARTITION OF consumer_inbox FOR VALUES FROM ('2026-12-23 00:00:00+00') TO ('2026-12-24 00:00:00+00');
CREATE TABLE change_log_2026_11 PARTITION OF change_log FOR VALUES FROM ('2026-11-01 00:00:00+00') TO ('2026-12-01 00:00:00+00');
CREATE TABLE change_log_2026_12 PARTITION OF change_log FOR VALUES FROM ('2026-12-01 00:00:00+00') TO ('2027-01-01 00:00:00+00');
CREATE TABLE change_log_2027_01 PARTITION OF change_log FOR VALUES FROM ('2027-01-01 00:00:00+00') TO ('2027-02-01 00:00:00+00');
CREATE TABLE change_log_2027_02 PARTITION OF change_log FOR VALUES FROM ('2027-02-01 00:00:00+00') TO ('2027-03-01 00:00:00+00');
CREATE TABLE audit_log_2026_11 PARTITION OF audit_log FOR VALUES FROM ('2026-11-01 00:00:00+00') TO ('2026-12-01 00:00:00+00');
CREATE TABLE audit_log_2026_12 PARTITION OF audit_log FOR VALUES FROM ('2026-12-01 00:00:00+00') TO ('2027-01-01 00:00:00+00');
CREATE TABLE audit_log_2027_01 PARTITION OF audit_log FOR VALUES FROM ('2027-01-01 00:00:00+00') TO ('2027-02-01 00:00:00+00');
CREATE TABLE audit_log_2027_02 PARTITION OF audit_log FOR VALUES FROM ('2027-02-01 00:00:00+00') TO ('2027-03-01 00:00:00+00');
CREATE TABLE audit_payloads_2026_11 PARTITION OF audit_payloads FOR VALUES FROM ('2026-11-01 00:00:00+00') TO ('2026-12-01 00:00:00+00');
CREATE TABLE audit_payloads_2026_12 PARTITION OF audit_payloads FOR VALUES FROM ('2026-12-01 00:00:00+00') TO ('2027-01-01 00:00:00+00');
CREATE TABLE audit_payloads_2027_01 PARTITION OF audit_payloads FOR VALUES FROM ('2027-01-01 00:00:00+00') TO ('2027-02-01 00:00:00+00');
CREATE TABLE audit_payloads_2027_02 PARTITION OF audit_payloads FOR VALUES FROM ('2027-02-01 00:00:00+00') TO ('2027-03-01 00:00:00+00');
INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to) VALUES
  ('outbox_2026_11_22', 'outbox', 'S', '2026-11-22 00:00:00+00', '2026-11-23 00:00:00+00'),
  ('outbox_2026_11_23', 'outbox', 'S', '2026-11-23 00:00:00+00', '2026-11-24 00:00:00+00'),
  ('outbox_2026_11_24', 'outbox', 'S', '2026-11-24 00:00:00+00', '2026-11-25 00:00:00+00'),
  ('outbox_2026_11_25', 'outbox', 'S', '2026-11-25 00:00:00+00', '2026-11-26 00:00:00+00'),
  ('outbox_2026_11_26', 'outbox', 'S', '2026-11-26 00:00:00+00', '2026-11-27 00:00:00+00'),
  ('outbox_2026_11_27', 'outbox', 'S', '2026-11-27 00:00:00+00', '2026-11-28 00:00:00+00'),
  ('outbox_2026_11_28', 'outbox', 'S', '2026-11-28 00:00:00+00', '2026-11-29 00:00:00+00'),
  ('outbox_2026_11_29', 'outbox', 'S', '2026-11-29 00:00:00+00', '2026-11-30 00:00:00+00'),
  ('outbox_2026_11_30', 'outbox', 'S', '2026-11-30 00:00:00+00', '2026-12-01 00:00:00+00'),
  ('outbox_2026_12_01', 'outbox', 'S', '2026-12-01 00:00:00+00', '2026-12-02 00:00:00+00'),
  ('outbox_2026_12_02', 'outbox', 'S', '2026-12-02 00:00:00+00', '2026-12-03 00:00:00+00'),
  ('outbox_2026_12_03', 'outbox', 'S', '2026-12-03 00:00:00+00', '2026-12-04 00:00:00+00'),
  ('outbox_2026_12_04', 'outbox', 'S', '2026-12-04 00:00:00+00', '2026-12-05 00:00:00+00'),
  ('outbox_2026_12_05', 'outbox', 'S', '2026-12-05 00:00:00+00', '2026-12-06 00:00:00+00'),
  ('outbox_2026_12_06', 'outbox', 'S', '2026-12-06 00:00:00+00', '2026-12-07 00:00:00+00'),
  ('outbox_2026_12_07', 'outbox', 'S', '2026-12-07 00:00:00+00', '2026-12-08 00:00:00+00'),
  ('outbox_2026_12_08', 'outbox', 'S', '2026-12-08 00:00:00+00', '2026-12-09 00:00:00+00'),
  ('outbox_2026_12_09', 'outbox', 'S', '2026-12-09 00:00:00+00', '2026-12-10 00:00:00+00'),
  ('outbox_2026_12_10', 'outbox', 'S', '2026-12-10 00:00:00+00', '2026-12-11 00:00:00+00'),
  ('outbox_2026_12_11', 'outbox', 'S', '2026-12-11 00:00:00+00', '2026-12-12 00:00:00+00'),
  ('outbox_2026_12_12', 'outbox', 'S', '2026-12-12 00:00:00+00', '2026-12-13 00:00:00+00'),
  ('outbox_2026_12_13', 'outbox', 'S', '2026-12-13 00:00:00+00', '2026-12-14 00:00:00+00'),
  ('outbox_2026_12_14', 'outbox', 'S', '2026-12-14 00:00:00+00', '2026-12-15 00:00:00+00'),
  ('outbox_2026_12_15', 'outbox', 'S', '2026-12-15 00:00:00+00', '2026-12-16 00:00:00+00'),
  ('outbox_2026_12_16', 'outbox', 'S', '2026-12-16 00:00:00+00', '2026-12-17 00:00:00+00'),
  ('outbox_2026_12_17', 'outbox', 'S', '2026-12-17 00:00:00+00', '2026-12-18 00:00:00+00'),
  ('outbox_2026_12_18', 'outbox', 'S', '2026-12-18 00:00:00+00', '2026-12-19 00:00:00+00'),
  ('outbox_2026_12_19', 'outbox', 'S', '2026-12-19 00:00:00+00', '2026-12-20 00:00:00+00'),
  ('outbox_2026_12_20', 'outbox', 'S', '2026-12-20 00:00:00+00', '2026-12-21 00:00:00+00'),
  ('outbox_2026_12_21', 'outbox', 'S', '2026-12-21 00:00:00+00', '2026-12-22 00:00:00+00'),
  ('outbox_2026_12_22', 'outbox', 'S', '2026-12-22 00:00:00+00', '2026-12-23 00:00:00+00'),
  ('outbox_2026_12_23', 'outbox', 'S', '2026-12-23 00:00:00+00', '2026-12-24 00:00:00+00'),
  ('consumer_inbox_2026_11_22', 'consumer_inbox', 'S', '2026-11-22 00:00:00+00', '2026-11-23 00:00:00+00'),
  ('consumer_inbox_2026_11_23', 'consumer_inbox', 'S', '2026-11-23 00:00:00+00', '2026-11-24 00:00:00+00'),
  ('consumer_inbox_2026_11_24', 'consumer_inbox', 'S', '2026-11-24 00:00:00+00', '2026-11-25 00:00:00+00'),
  ('consumer_inbox_2026_11_25', 'consumer_inbox', 'S', '2026-11-25 00:00:00+00', '2026-11-26 00:00:00+00'),
  ('consumer_inbox_2026_11_26', 'consumer_inbox', 'S', '2026-11-26 00:00:00+00', '2026-11-27 00:00:00+00'),
  ('consumer_inbox_2026_11_27', 'consumer_inbox', 'S', '2026-11-27 00:00:00+00', '2026-11-28 00:00:00+00'),
  ('consumer_inbox_2026_11_28', 'consumer_inbox', 'S', '2026-11-28 00:00:00+00', '2026-11-29 00:00:00+00'),
  ('consumer_inbox_2026_11_29', 'consumer_inbox', 'S', '2026-11-29 00:00:00+00', '2026-11-30 00:00:00+00'),
  ('consumer_inbox_2026_11_30', 'consumer_inbox', 'S', '2026-11-30 00:00:00+00', '2026-12-01 00:00:00+00'),
  ('consumer_inbox_2026_12_01', 'consumer_inbox', 'S', '2026-12-01 00:00:00+00', '2026-12-02 00:00:00+00'),
  ('consumer_inbox_2026_12_02', 'consumer_inbox', 'S', '2026-12-02 00:00:00+00', '2026-12-03 00:00:00+00'),
  ('consumer_inbox_2026_12_03', 'consumer_inbox', 'S', '2026-12-03 00:00:00+00', '2026-12-04 00:00:00+00'),
  ('consumer_inbox_2026_12_04', 'consumer_inbox', 'S', '2026-12-04 00:00:00+00', '2026-12-05 00:00:00+00'),
  ('consumer_inbox_2026_12_05', 'consumer_inbox', 'S', '2026-12-05 00:00:00+00', '2026-12-06 00:00:00+00'),
  ('consumer_inbox_2026_12_06', 'consumer_inbox', 'S', '2026-12-06 00:00:00+00', '2026-12-07 00:00:00+00'),
  ('consumer_inbox_2026_12_07', 'consumer_inbox', 'S', '2026-12-07 00:00:00+00', '2026-12-08 00:00:00+00'),
  ('consumer_inbox_2026_12_08', 'consumer_inbox', 'S', '2026-12-08 00:00:00+00', '2026-12-09 00:00:00+00'),
  ('consumer_inbox_2026_12_09', 'consumer_inbox', 'S', '2026-12-09 00:00:00+00', '2026-12-10 00:00:00+00'),
  ('consumer_inbox_2026_12_10', 'consumer_inbox', 'S', '2026-12-10 00:00:00+00', '2026-12-11 00:00:00+00'),
  ('consumer_inbox_2026_12_11', 'consumer_inbox', 'S', '2026-12-11 00:00:00+00', '2026-12-12 00:00:00+00'),
  ('consumer_inbox_2026_12_12', 'consumer_inbox', 'S', '2026-12-12 00:00:00+00', '2026-12-13 00:00:00+00'),
  ('consumer_inbox_2026_12_13', 'consumer_inbox', 'S', '2026-12-13 00:00:00+00', '2026-12-14 00:00:00+00'),
  ('consumer_inbox_2026_12_14', 'consumer_inbox', 'S', '2026-12-14 00:00:00+00', '2026-12-15 00:00:00+00'),
  ('consumer_inbox_2026_12_15', 'consumer_inbox', 'S', '2026-12-15 00:00:00+00', '2026-12-16 00:00:00+00'),
  ('consumer_inbox_2026_12_16', 'consumer_inbox', 'S', '2026-12-16 00:00:00+00', '2026-12-17 00:00:00+00'),
  ('consumer_inbox_2026_12_17', 'consumer_inbox', 'S', '2026-12-17 00:00:00+00', '2026-12-18 00:00:00+00'),
  ('consumer_inbox_2026_12_18', 'consumer_inbox', 'S', '2026-12-18 00:00:00+00', '2026-12-19 00:00:00+00'),
  ('consumer_inbox_2026_12_19', 'consumer_inbox', 'S', '2026-12-19 00:00:00+00', '2026-12-20 00:00:00+00'),
  ('consumer_inbox_2026_12_20', 'consumer_inbox', 'S', '2026-12-20 00:00:00+00', '2026-12-21 00:00:00+00'),
  ('consumer_inbox_2026_12_21', 'consumer_inbox', 'S', '2026-12-21 00:00:00+00', '2026-12-22 00:00:00+00'),
  ('consumer_inbox_2026_12_22', 'consumer_inbox', 'S', '2026-12-22 00:00:00+00', '2026-12-23 00:00:00+00'),
  ('consumer_inbox_2026_12_23', 'consumer_inbox', 'S', '2026-12-23 00:00:00+00', '2026-12-24 00:00:00+00'),
  ('change_log_2026_11', 'change_log', 'S', '2026-11-01 00:00:00+00', '2026-12-01 00:00:00+00'),
  ('change_log_2026_12', 'change_log', 'S', '2026-12-01 00:00:00+00', '2027-01-01 00:00:00+00'),
  ('change_log_2027_01', 'change_log', 'S', '2027-01-01 00:00:00+00', '2027-02-01 00:00:00+00'),
  ('change_log_2027_02', 'change_log', 'S', '2027-02-01 00:00:00+00', '2027-03-01 00:00:00+00'),
  ('audit_log_2026_11', 'audit_log', 'L', '2026-11-01 00:00:00+00', '2026-12-01 00:00:00+00'),
  ('audit_log_2026_12', 'audit_log', 'L', '2026-12-01 00:00:00+00', '2027-01-01 00:00:00+00'),
  ('audit_log_2027_01', 'audit_log', 'L', '2027-01-01 00:00:00+00', '2027-02-01 00:00:00+00'),
  ('audit_log_2027_02', 'audit_log', 'L', '2027-02-01 00:00:00+00', '2027-03-01 00:00:00+00'),
  ('audit_payloads_2026_11', 'audit_payloads', 'L', '2026-11-01 00:00:00+00', '2026-12-01 00:00:00+00'),
  ('audit_payloads_2026_12', 'audit_payloads', 'L', '2026-12-01 00:00:00+00', '2027-01-01 00:00:00+00'),
  ('audit_payloads_2027_01', 'audit_payloads', 'L', '2027-01-01 00:00:00+00', '2027-02-01 00:00:00+00'),
  ('audit_payloads_2027_02', 'audit_payloads', 'L', '2027-02-01 00:00:00+00', '2027-03-01 00:00:00+00');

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

CREATE FUNCTION ops.next_sync_id(n int DEFAULT 1) RETURNS bigint LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, ops AS $f$
DECLARE
  v_last bigint;
BEGIN
  IF n IS NULL OR n < 1 OR n > 100000 THEN
    RAISE EXCEPTION 'ops.next_sync_id: n must be between 1 and 100000' USING ERRCODE = '22023';
  END IF;
  INSERT INTO public.workspace_sync (workspace_id, last_sync_id)
  VALUES (nullif(current_setting('app.workspace_id', true), '')::uuid, n)
  ON CONFLICT (workspace_id) DO UPDATE SET last_sync_id = workspace_sync.last_sync_id + n, updated_at = now()
  RETURNING last_sync_id INTO v_last;
  RETURN v_last;
END
$f$;

-- metadata of an audit row: ids and enums only (06 12.2); free text about a person belongs in audit_payloads
CREATE FUNCTION audit.check_metadata(p jsonb) RETURNS jsonb LANGUAGE plpgsql IMMUTABLE SET search_path = pg_catalog AS $f$
DECLARE
  k text;
  v jsonb;
BEGIN
  IF p IS NULL THEN
    RETURN '{}'::jsonb;
  END IF;
  IF jsonb_typeof(p) <> 'object' THEN
    RAISE EXCEPTION 'audit metadata must be a JSON object' USING ERRCODE = '22023';
  END IF;
  FOR k, v IN SELECT * FROM jsonb_each(p) LOOP
    IF k = 'v' AND v = '1'::jsonb THEN
      CONTINUE;
    ELSIF k = 'restricted' AND jsonb_typeof(v) = 'boolean' THEN
      CONTINUE;
    ELSIF k IN ('level_id', 'import_job_id') AND jsonb_typeof(v) = 'string' AND (v #>> '{}') ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN
      CONTINUE;
    ELSIF k IN ('via', 'reason', 'category') AND jsonb_typeof(v) = 'string' AND (v #>> '{}') ~ '^[a-z0-9_.:-]{1,64}$' THEN
      CONTINUE;
    END IF;
    RAISE EXCEPTION 'audit metadata key % is not allowed or its value is not an id or enum', k USING ERRCODE = '22023';
  END LOOP;
  RETURN p;
END
$f$;

-- canonical JSON (RFC 8785 key order and number-free scalars) of one audit_payloads row; before and after are refused until the U64 canonicalizer exists
CREATE FUNCTION audit.payload_canonical(r public.audit_payloads) RETURNS text LANGUAGE plpgsql IMMUTABLE SET search_path = pg_catalog AS $f$
BEGIN
  IF r.before IS NOT NULL OR r.after IS NOT NULL THEN
    RAISE EXCEPTION 'audit.payload_canonical: before and after need the U64 canonical encoder' USING ERRCODE = '0A000';
  END IF;
  RETURN '{"actor_label":' || coalesce(to_jsonb(r.actor_label)::text, 'null')
    || ',"after":null,"before":null'
    || ',"created_at":' || to_jsonb(to_char(r.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"'))::text
    || ',"erased_at":' || coalesce(to_jsonb(to_char(r.erased_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"'))::text, 'null')
    || ',"id":' || to_jsonb(r.id::text)::text
    || ',"ip":' || coalesce(to_jsonb(host(r.ip))::text, 'null')
    || ',"target_label":' || coalesce(to_jsonb(r.target_label)::text, 'null')
    || ',"user_agent":' || coalesce(to_jsonb(r.user_agent)::text, 'null')
    || ',"workspace_id":' || to_jsonb(r.workspace_id::text)::text || '}';
END
$f$;

CREATE FUNCTION audit.write(p_action text, p_level text, p_outcome text, p_target_type text, p_target_id uuid, p_meta jsonb) RETURNS void
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, audit AS $f$
DECLARE
  v_id uuid := gen_random_uuid();
  v_now timestamptz := now();
  v_ws uuid := nullif(current_setting('app.workspace_id', true), '')::uuid;
  v_meta jsonb := audit.check_metadata(p_meta);
  v_pay public.audit_payloads;
BEGIN
  IF v_ws IS NULL THEN
    RAISE EXCEPTION 'audit.write: no workspace in the transaction' USING ERRCODE = '42501';
  END IF;
  INSERT INTO public.audit_payloads (id, created_at, workspace_id) VALUES (v_id, v_now, v_ws) RETURNING * INTO v_pay;
  INSERT INTO public.audit_log (id, created_at, workspace_id, payload_hash, actor_type, actor_id, action, level, category, target_type, target_id, outcome, metadata)
  VALUES (v_id, v_now, v_ws, sha256(convert_to(audit.payload_canonical(v_pay), 'UTF8')),
    coalesce(nullif(current_setting('app.actor_type', true), ''), 'anonymous'), nullif(current_setting('app.user_id', true), '')::uuid,
    p_action, coalesce(p_level, 'log'), coalesce(v_meta ->> 'category', CASE WHEN p_level = 'security' THEN 'security' ELSE 'config' END),
    p_target_type, p_target_id, coalesce(p_outcome, 'success'), v_meta);
END
$f$;

-- only the sealer's one transition is allowed: all chain columns NULL to values together, every other column unchanged
CREATE FUNCTION audit.guard_immutable() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF TG_OP = 'UPDATE' THEN
    IF OLD.workspace_seq IS NULL AND OLD.prev_hash IS NULL AND OLD.row_hash IS NULL AND OLD.sealed_at IS NULL
       AND NEW.workspace_seq >= 1 AND NEW.sealed_at IS NOT NULL AND octet_length(NEW.row_hash) = 32
       AND ((NEW.workspace_seq = 1 AND NEW.prev_hash IS NULL) OR octet_length(NEW.prev_hash) = 32)
       AND ROW(NEW.id, NEW.created_at, NEW.workspace_id, NEW.payload_hash, NEW.actor_type, NEW.actor_id, NEW.on_behalf_of_user_id, NEW.session_id, NEW.elevation_id, NEW.action, NEW.level, NEW.category, NEW.target_type, NEW.target_id, NEW.outcome, NEW.request_id, NEW.metadata)
          IS NOT DISTINCT FROM ROW(OLD.id, OLD.created_at, OLD.workspace_id, OLD.payload_hash, OLD.actor_type, OLD.actor_id, OLD.on_behalf_of_user_id, OLD.session_id, OLD.elevation_id, OLD.action, OLD.level, OLD.category, OLD.target_type, OLD.target_id, OLD.outcome, OLD.request_id, OLD.metadata) THEN
      RETURN NEW;
    END IF;
  END IF;
  RAISE EXCEPTION 'audit_log is append-only (only the sealer may set all four chain columns at once)' USING ERRCODE = '42501';
END
$f$;

CREATE TRIGGER audit_log_immutable BEFORE UPDATE OR DELETE ON audit_log FOR EACH ROW EXECUTE FUNCTION audit.guard_immutable();
CREATE TRIGGER audit_log_no_truncate BEFORE TRUNCATE ON audit_log FOR EACH STATEMENT EXECUTE FUNCTION audit.guard_immutable();

REVOKE ALL ON FUNCTION ops.next_sync_id(int), audit.write(text, text, text, text, uuid, jsonb), audit.guard_immutable(), audit.check_metadata(jsonb), audit.payload_canonical(public.audit_payloads) FROM PUBLIC;
REVOKE ALL ON SCHEMA ops, audit FROM PUBLIC;
