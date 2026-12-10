-- +module: platform
-- +phase: expand
-- Owner: F00 (U108, first file). integrations, user_integration_accounts and integration_event_receipts of data-model 06 sections 5.1 to 5.3. Additive: nothing
-- existing is altered. integrations and user_integration_accounts are tenant tables (ENABLE and FORCE RLS with the DEC-1 ws_isolation policy, UNIQUE (workspace_id, id));
-- ids have no default (callers supply UUIDv7). integration_event_receipts is PART-M (monthly on created_at, class M, 90 days by partition drop): PK (id, created_at),
-- the tenant unique is (workspace_id, id, created_at), and it keeps a logical reference to integrations (the documented partitioned-table exception, data-model 06
-- section 0; docs ddl 06 has no FK line for it). Its DEFAULT partition and the three bootstrap months are registered in partition_registry and carry ENABLE and FORCE RLS.
-- Foreign keys: integrations.team_id -> teams and user_integration_accounts.user_id -> users do not exist yet (teams, users: F02-48); the FKs are added by the
-- identity base unit (rule of db/migrations-order.md; OPEN item of the PR). user_integration_accounts -> integrations is created here (docs ddl 06).
-- Grants (draqen_app only; nothing for PUBLIC or any other role). Integrations are soft-deleted: no DELETE (the 30 day purge and the tick-integrations sweeps run
-- as draqen_system, whose policies and column grants belong to the unit that writes the sweeps; OPEN). The envelope columns are readable by the app role (the
-- connectors decrypt them after the claim). Receipts are appended and their status corrected; they are never deleted by the app (partition drop).
-- OPEN (PR): the default-guard trigger on the new DEFAULT partition and the sweeps' draqen_system access. The partition_gate row is inserted below (empty at creation).
-- +goose Up

CREATE TABLE integrations (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  type text NOT NULL CHECK (type IN ('github', 'gitlab', 'bitbucket', 'slack', 'teams', 'email_sender', 'email_inbound', 'linear', 'jira_cloud', 'jira_server')),
  name text NOT NULL,
  scope_type text NOT NULL DEFAULT 'workspace' CHECK (scope_type IN ('workspace', 'team')),
  team_id uuid,
  variant text NOT NULL DEFAULT 'cloud' CHECK (variant IN ('cloud', 'self_hosted')),
  base_url text CHECK (base_url IS NULL OR base_url ~ '^https://'),
  custom_ca_pem text,
  auth_method text NOT NULL CHECK (auth_method IN ('oauth', 'token', 'pat', 'app_install', 'smtp', 'ses_iam', 'sendgrid_key', 'mailgun_key', 'imap', 'api_key')),
  config jsonb NOT NULL DEFAULT '{}'::jsonb,
  config_enc bytea,
  config_dek_wrapped bytea,
  config_kek_id text,
  config_enc_version smallint NOT NULL DEFAULT 1,
  secret_expires_at timestamptz,
  status text NOT NULL DEFAULT 'not_setup' CHECK (status IN ('not_setup', 'connected', 'degraded', 'error', 'needs_reauth', 'disabled')),
  status_detail text,
  external_account_id text,
  external_account_name text,
  last_checked_at timestamptz,
  last_event_at timestamptz,
  last_error_at timestamptz,
  next_check_at timestamptz,
  error_count_24h int NOT NULL DEFAULT 0 CHECK (error_count_24h >= 0),
  connected_by_id uuid,
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  deleted_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  CHECK ((scope_type = 'team') = (team_id IS NOT NULL)),
  CHECK (variant = 'cloud' OR base_url IS NOT NULL)
);
CREATE UNIQUE INDEX ux_integrations_external_account ON integrations (workspace_id, type, external_account_id) WHERE external_account_id IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX ix_integrations_type ON integrations (workspace_id, type) WHERE deleted_at IS NULL;
CREATE INDEX ix_integrations_status ON integrations (workspace_id, status);
CREATE INDEX ix_integrations_team_id ON integrations (workspace_id, team_id) WHERE team_id IS NOT NULL;
CREATE INDEX ix_integrations_next_check ON integrations (next_check_at) WHERE next_check_at IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX ix_integrations_secret_expiry ON integrations (secret_expires_at) WHERE secret_expires_at IS NOT NULL AND deleted_at IS NULL;

CREATE TABLE user_integration_accounts (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  user_id uuid NOT NULL,
  integration_id uuid NOT NULL,
  external_user_id text NOT NULL,
  external_handle text,
  token_enc bytea,
  token_dek_wrapped bytea,
  token_kek_id text,
  scopes text[] NOT NULL DEFAULT '{}',
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'revoked', 'needs_reauth')),
  linked_at timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (integration_id, user_id),
  UNIQUE (integration_id, external_user_id),
  FOREIGN KEY (workspace_id, integration_id) REFERENCES integrations (workspace_id, id)
);
CREATE INDEX ix_user_integration_accounts_user ON user_integration_accounts (workspace_id, user_id);

CREATE TABLE integration_event_receipts (
  id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  workspace_id uuid NOT NULL,
  integration_id uuid NOT NULL,
  provider_delivery_id text NOT NULL,
  event_type text NOT NULL,
  status text NOT NULL CHECK (status IN ('processed', 'duplicate', 'rejected_signature', 'ignored', 'error')),
  payload_sha256 bytea NOT NULL CHECK (octet_length(payload_sha256) = 32),
  error text,
  PRIMARY KEY (id, created_at),
  UNIQUE (workspace_id, id, created_at)
) PARTITION BY RANGE (created_at);
CREATE INDEX ix_integration_event_receipts_list ON integration_event_receipts (workspace_id, integration_id, created_at DESC);

CREATE TABLE integration_event_receipts_default PARTITION OF integration_event_receipts DEFAULT;
CREATE TABLE integration_event_receipts_2026_12 PARTITION OF integration_event_receipts FOR VALUES FROM ('2026-12-01 00:00:00+00') TO ('2027-01-01 00:00:00+00');
CREATE TABLE integration_event_receipts_2027_01 PARTITION OF integration_event_receipts FOR VALUES FROM ('2027-01-01 00:00:00+00') TO ('2027-02-01 00:00:00+00');
CREATE TABLE integration_event_receipts_2027_02 PARTITION OF integration_event_receipts FOR VALUES FROM ('2027-02-01 00:00:00+00') TO ('2027-03-01 00:00:00+00');
INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to) VALUES
  ('integration_event_receipts_default', 'integration_event_receipts', 'M', '-infinity', 'infinity'),
  ('integration_event_receipts_2026_12', 'integration_event_receipts', 'M', '2026-12-01 00:00:00+00', '2027-01-01 00:00:00+00'),
  ('integration_event_receipts_2027_01', 'integration_event_receipts', 'M', '2027-01-01 00:00:00+00', '2027-02-01 00:00:00+00'),
  ('integration_event_receipts_2027_02', 'integration_event_receipts', 'M', '2027-02-01 00:00:00+00', '2027-03-01 00:00:00+00');

ALTER TABLE integrations ENABLE ROW LEVEL SECURITY;
ALTER TABLE integrations FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON integrations USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE user_integration_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE user_integration_accounts FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON user_integration_accounts USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
INSERT INTO partition_gate (parent_table, default_rows) VALUES ('integration_event_receipts', 0);

ALTER TABLE integration_event_receipts ENABLE ROW LEVEL SECURITY;
ALTER TABLE integration_event_receipts FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON integration_event_receipts USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE integration_event_receipts_default ENABLE ROW LEVEL SECURITY;
ALTER TABLE integration_event_receipts_default FORCE ROW LEVEL SECURITY;
ALTER TABLE integration_event_receipts_2026_12 ENABLE ROW LEVEL SECURITY;
ALTER TABLE integration_event_receipts_2026_12 FORCE ROW LEVEL SECURITY;
ALTER TABLE integration_event_receipts_2027_01 ENABLE ROW LEVEL SECURITY;
ALTER TABLE integration_event_receipts_2027_01 FORCE ROW LEVEL SECURITY;
ALTER TABLE integration_event_receipts_2027_02 ENABLE ROW LEVEL SECURITY;
ALTER TABLE integration_event_receipts_2027_02 FORCE ROW LEVEL SECURITY;

CREATE OR REPLACE FUNCTION set_updated_at() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END
$f$;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON integrations FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON user_integration_accounts FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON integrations, user_integration_accounts, integration_event_receipts FROM PUBLIC;
REVOKE ALL ON integration_event_receipts_default, integration_event_receipts_2026_12, integration_event_receipts_2027_01, integration_event_receipts_2027_02 FROM PUBLIC;
REVOKE ALL ON FUNCTION set_updated_at() FROM PUBLIC;

GRANT SELECT, INSERT ON integrations, integration_event_receipts TO draqen_app;
GRANT SELECT, INSERT, DELETE ON user_integration_accounts TO draqen_app;
GRANT UPDATE (name, scope_type, team_id, variant, base_url, custom_ca_pem, auth_method, config, config_enc, config_dek_wrapped, config_kek_id, config_enc_version, secret_expires_at, status, status_detail, external_account_id, external_account_name, last_checked_at, last_event_at, last_error_at, next_check_at, error_count_24h, connected_by_id, version, deleted_at, updated_at) ON integrations TO draqen_app;
GRANT UPDATE (external_handle, token_enc, token_dek_wrapped, token_kek_id, scopes, status, linked_at, updated_at) ON user_integration_accounts TO draqen_app;
GRANT UPDATE (status, error) ON integration_event_receipts TO draqen_app;
GRANT SELECT, INSERT ON integration_event_receipts_default, integration_event_receipts_2026_12, integration_event_receipts_2027_01, integration_event_receipts_2027_02 TO draqen_app;
GRANT UPDATE (status, error) ON integration_event_receipts_default, integration_event_receipts_2026_12, integration_event_receipts_2027_01, integration_event_receipts_2027_02 TO draqen_app;
