-- +module: email
-- +phase: expand
-- Owner: F16 module (email), written by F14 (F14-44, data-model 05 section 13 step 9)
-- email_domains (6.1), intake_sources (6.2) and email_addresses (6.3). Global unique keys by design (section 8): email_domains.domain and email_addresses.address are unique across the instance (inbound routing
-- maps an address to one workspace). intake_sources.initial_status_id has no foreign key (statuses, F06-01, not merged). Foreign keys to integrations (platform) are composite tenant keys.
-- Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE. The cross-tenant resolution of an address is the definer function of the resolve file.
-- +goose Up
CREATE TABLE email_domains (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  domain citext NOT NULL,
  integration_id uuid,
  status text NOT NULL DEFAULT 'pending',
  spf_status text NOT NULL DEFAULT 'unknown',
  dkim_status text NOT NULL DEFAULT 'unknown',
  dmarc_status text NOT NULL DEFAULT 'unknown',
  dns_records jsonb NOT NULL,
  last_checked_at timestamptz,
  verified_at timestamptz,
  next_check_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (domain::text = lower(domain::text)),
  CHECK (status IN ('pending', 'verified', 'failed', 'disabled')),
  CHECK (spf_status IN ('unknown', 'pass', 'fail', 'missing')),
  CHECK (dkim_status IN ('unknown', 'pass', 'fail', 'missing')),
  CHECK (dmarc_status IN ('unknown', 'pass', 'fail', 'missing')),
  CHECK (jsonb_typeof(dns_records) = 'object'),
  CONSTRAINT fk_email_domains_integration_id FOREIGN KEY (workspace_id, integration_id) REFERENCES integrations (workspace_id, id)
);
CREATE INDEX ix_email_domains_workspace_id ON email_domains (workspace_id);
CREATE INDEX ix_email_domains_next_check_at ON email_domains (next_check_at) WHERE status in ('pending','verified');
CREATE INDEX ix_email_domains_integration_id ON email_domains (workspace_id, integration_id) WHERE integration_id IS NOT NULL;
CREATE UNIQUE INDEX ux_email_domains_domain ON email_domains (domain);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON email_domains FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE intake_sources (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  kind text NOT NULL,
  name text NOT NULL,
  team_id uuid NOT NULL,
  issue_type_id uuid,
  integration_id uuid,
  template_id uuid,
  default_priority smallint,
  default_assignee_id uuid,
  initial_status_id uuid,
  default_visibility text NOT NULL DEFAULT 'customer_shared',
  is_enabled boolean NOT NULL DEFAULT true,
  config jsonb NOT NULL DEFAULT '{}',
  last_received_at timestamptz,
  archived_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (kind IN ('email', 'form', 'slack', 'api')),
  CHECK (default_priority BETWEEN 0 AND 4),
  CHECK (default_visibility IN ('customer_shared', 'internal')),
  CHECK ((kind = 'slack') = (integration_id IS NOT NULL)),
  CHECK (kind <> 'email' OR config = '{}'),
  CHECK (jsonb_typeof(config) = 'object'),
  CONSTRAINT fk_intake_sources_integration_id FOREIGN KEY (workspace_id, integration_id) REFERENCES integrations (workspace_id, id),
  CONSTRAINT fk_intake_sources_issue_type_id FOREIGN KEY (workspace_id, issue_type_id) REFERENCES issue_types (workspace_id, id),
  CONSTRAINT fk_intake_sources_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CONSTRAINT fk_intake_sources_template_id FOREIGN KEY (workspace_id, template_id) REFERENCES issue_templates (workspace_id, id),
  CONSTRAINT fk_intake_sources_default_assignee_id FOREIGN KEY (default_assignee_id) REFERENCES users (id)
);
CREATE INDEX ix_intake_sources_team_id ON intake_sources (workspace_id, team_id) WHERE archived_at is null;
CREATE INDEX ix_intake_sources_kind ON intake_sources (workspace_id, kind);
CREATE INDEX ix_intake_sources_integration_id ON intake_sources (workspace_id, integration_id) WHERE integration_id IS NOT NULL;
CREATE INDEX ix_intake_sources_issue_type_id ON intake_sources (workspace_id, issue_type_id) WHERE issue_type_id IS NOT NULL;
CREATE INDEX ix_intake_sources_template_id ON intake_sources (workspace_id, template_id) WHERE template_id IS NOT NULL;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON intake_sources FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE email_addresses (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  intake_source_id uuid NOT NULL,
  address citext NOT NULL,
  display_name text,
  domain_id uuid,
  inbound_mode text NOT NULL,
  inbound_integration_id uuid,
  inbound_state text NOT NULL DEFAULT 'unverified',
  inbound_last_polled_at timestamptz,
  inbound_cursor text,
  inbound_last_error text,
  outbound_integration_id uuid,
  reply_to_mode text NOT NULL DEFAULT 'same',
  sender_policy text NOT NULL DEFAULT 'anyone',
  unknown_sender_action text NOT NULL DEFAULT 'quarantine',
  send_ack boolean NOT NULL DEFAULT true,
  ack_template_key text NOT NULL DEFAULT 'ticket_received',
  signature_json jsonb,
  signature_text text,
  max_attachment_bytes int NOT NULL DEFAULT 10485760,
  is_enabled boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (address::text = lower(address::text)),
  CHECK (inbound_mode IN ('ses', 'imap', 'forward')),
  CHECK (inbound_state IN ('unverified', 'ok', 'error', 'disabled')),
  CHECK (inbound_mode <> 'imap' OR inbound_integration_id IS NOT NULL),
  CHECK (reply_to_mode IN ('same', 'token')),
  CHECK (sender_policy IN ('anyone', 'known_domains', 'known_contacts')),
  CHECK (unknown_sender_action IN ('quarantine', 'reject_silent', 'create_ticket')),
  CHECK (max_attachment_bytes > 0),
  CONSTRAINT fk_email_addresses_domain_id FOREIGN KEY (workspace_id, domain_id) REFERENCES email_domains (workspace_id, id) ON DELETE SET NULL (domain_id),
  CONSTRAINT fk_email_addresses_intake_source_id FOREIGN KEY (workspace_id, intake_source_id) REFERENCES intake_sources (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_email_addresses_inbound_integration_id FOREIGN KEY (workspace_id, inbound_integration_id) REFERENCES integrations (workspace_id, id),
  CONSTRAINT fk_email_addresses_outbound_integration_id FOREIGN KEY (workspace_id, outbound_integration_id) REFERENCES integrations (workspace_id, id)
);
CREATE INDEX ix_email_addresses_is_enabled ON email_addresses (workspace_id, is_enabled);
CREATE INDEX ix_email_addresses_inbound_mode_inbound_polled_at ON email_addresses (inbound_mode, inbound_last_polled_at) WHERE inbound_mode='imap' and is_enabled;
CREATE INDEX ix_email_addresses_domain_id ON email_addresses (workspace_id, domain_id) WHERE domain_id IS NOT NULL;
CREATE INDEX ix_email_addresses_inbound_integration_id ON email_addresses (workspace_id, inbound_integration_id) WHERE inbound_integration_id IS NOT NULL;
CREATE INDEX ix_email_addresses_intake_source_id ON email_addresses (workspace_id, intake_source_id);
CREATE INDEX ix_email_addresses_outbound_integration_id ON email_addresses (workspace_id, outbound_integration_id) WHERE outbound_integration_id IS NOT NULL;
CREATE UNIQUE INDEX ux_email_addresses_address ON email_addresses (address);
CREATE UNIQUE INDEX ux_email_addresses_source ON email_addresses (intake_source_id);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON email_addresses FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON email_domains, intake_sources, email_addresses FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON email_domains, intake_sources, email_addresses TO draqen_app;
