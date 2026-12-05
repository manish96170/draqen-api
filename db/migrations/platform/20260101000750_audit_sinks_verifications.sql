-- +module: platform
-- +phase: expand
-- Owner: F00 (U112). audit_verifications and audit_sinks of data-model 06 sections 12.4 and 12.5 (the audit tables not in U64). Additive: nothing existing is
-- altered. Both are tenant tables: ENABLE and FORCE RLS with the DEC-1 ws_isolation policy and UNIQUE (workspace_id, id); ids have no default (callers supply UUIDv7).
-- Foreign keys: docs ddl 06 has none for these tables. audit_verifications.requested_by_id references users(id) in data-model terms (schema.json extracts it): users
-- does not exist yet, the FK is added by the identity base unit (F02-48) (rule of db/migrations-order.md; OPEN item of the PR).
-- Grants (draqen_app only, nothing for PUBLIC or any other role). Verifications are read, created, advanced by the verify job (status, counters, report, finished_at)
-- and deleted (2 year retention); sinks are read, created, edited, deleted, and the delivery state (cursor_seq, last_*, consecutive_failures) is updated by the
-- events-audit-siem consumer, which runs as the app role after the claim. The envelope columns of a sink are readable by the app role (the consumer decrypts them).
-- +goose Up

CREATE TABLE audit_verifications (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  requested_by_id uuid NOT NULL,
  seq_from bigint,
  seq_to bigint,
  status text NOT NULL CHECK (status IN ('running', 'ok', 'broken', 'failed')),
  rows_checked bigint NOT NULL DEFAULT 0 CHECK (rows_checked >= 0),
  first_bad_seq bigint,
  anchor_mismatch boolean NOT NULL DEFAULT false,
  finished_at timestamptz,
  report jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  CHECK (seq_from IS NULL OR seq_to IS NULL OR seq_to >= seq_from)
);

CREATE TABLE audit_sinks (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  kind text NOT NULL CHECK (kind IN ('s3', 'webhook', 'splunk_hec', 'syslog')),
  name text NOT NULL,
  config jsonb NOT NULL,
  config_enc bytea,
  config_dek_wrapped bytea,
  config_kek_id text,
  min_level text NOT NULL DEFAULT 'log' CHECK (min_level IN ('log', 'security')),
  categories text[],
  is_enabled boolean NOT NULL DEFAULT true,
  cursor_seq bigint NOT NULL DEFAULT 0 CHECK (cursor_seq >= 0),
  last_delivery_at timestamptz,
  last_error_at timestamptz,
  consecutive_failures int NOT NULL DEFAULT 0 CHECK (consecutive_failures >= 0),
  filter_restricted text NOT NULL DEFAULT 'drop' CHECK (filter_restricted IN ('drop', 'redact', 'include')),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id)
);
CREATE INDEX ix_audit_sinks_enabled ON audit_sinks (workspace_id, is_enabled);

ALTER TABLE audit_verifications ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_verifications FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON audit_verifications USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE audit_sinks ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_sinks FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON audit_sinks USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE OR REPLACE FUNCTION set_updated_at() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END
$f$;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON audit_verifications FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON audit_sinks FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON audit_verifications, audit_sinks FROM PUBLIC;
REVOKE ALL ON FUNCTION set_updated_at() FROM PUBLIC;

GRANT SELECT, INSERT, DELETE ON audit_verifications, audit_sinks TO draqen_app;
GRANT UPDATE (status, rows_checked, first_bad_seq, anchor_mismatch, finished_at, report, updated_at) ON audit_verifications TO draqen_app;
GRANT UPDATE (name, config, config_enc, config_dek_wrapped, config_kek_id, min_level, categories, is_enabled, cursor_seq, last_delivery_at, last_error_at, consecutive_failures, filter_restricted, updated_at) ON audit_sinks TO draqen_app;
