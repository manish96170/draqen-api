-- +module: customers
-- +phase: expand
-- Owner: F14 module (customers) (F14-44, data-model 05 section 13 step 3)
-- customer_tiers (3.1), customers (3.2), customer_health_configs (3.3), customer_domains (3.4), customer_contacts (3.5) and customer_notes (3.8). The sla module runs first (modules.yaml depends),
-- so the foreign keys to sla_policies and calendars are inline (option (a), design note 5.3). customers.import_job_id has no foreign key (import_jobs is a platform table of F00-U106, not merged);
-- customers.organization_id points at workspace_organizations (identity). User references point at users(id) (users are global, 05 section 0).
-- Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE on every table. The restrictive guard (internal members only) on notes and health configs is in the rls file.
-- +goose Up
CREATE TABLE customer_tiers (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  key text NOT NULL,
  name text NOT NULL,
  color text,
  sort_key text COLLATE "C" NOT NULL,
  sla_policy_id uuid,
  sla_calendar_id uuid,
  is_default boolean NOT NULL DEFAULT false,
  archived_at timestamptz,
  version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (key ~ '^[a-z0-9_]{1,40}$'),
  CHECK (color ~ '^#[0-9A-Fa-f]{6}$'),
  CHECK (version >= 1),
  CONSTRAINT fk_customer_tiers_sla_calendar_id FOREIGN KEY (workspace_id, sla_calendar_id) REFERENCES calendars (workspace_id, id) ON DELETE SET NULL (sla_calendar_id),
  CONSTRAINT fk_customer_tiers_sla_policy_id FOREIGN KEY (workspace_id, sla_policy_id) REFERENCES sla_policies (workspace_id, id) ON DELETE SET NULL (sla_policy_id)
);
CREATE INDEX ix_customer_tiers_sort_key ON customer_tiers (workspace_id, sort_key) WHERE archived_at is null;
CREATE INDEX ix_customer_tiers_sla_calendar_id ON customer_tiers (workspace_id, sla_calendar_id) WHERE sla_calendar_id IS NOT NULL;
CREATE INDEX ix_customer_tiers_sla_policy_id ON customer_tiers (workspace_id, sla_policy_id) WHERE sla_policy_id IS NOT NULL;
CREATE UNIQUE INDEX ux_customer_tiers_key ON customer_tiers (workspace_id, key);
CREATE UNIQUE INDEX ux_customer_tiers_default ON customer_tiers (workspace_id) WHERE is_default AND archived_at IS NULL;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON customer_tiers FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE customers (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  name text NOT NULL,
  slug text NOT NULL,
  status text NOT NULL DEFAULT 'active',
  tier_id uuid,
  organization_id uuid,
  owner_id uuid,
  description_json jsonb,
  description_text text,
  website_url text,
  logo_file_id uuid,
  contract_plan text,
  contract_start date,
  contract_end date,
  arr_cents bigint,
  currency char(3),
  arr_base_cents bigint,
  arr_base_fx_version text,
  visibility_mode text,
  visibility_filter jsonb,
  visibility_filter_version int NOT NULL DEFAULT 0,
  hide_label_id uuid,
  assignee_display text,
  sla_policy_id uuid,
  sla_calendar_id uuid,
  health_score smallint,
  health_band text,
  health_signals jsonb,
  health_computed_at timestamptz,
  open_issue_count int NOT NULL DEFAULT 0,
  breached_open_count int NOT NULL DEFAULT 0,
  last_activity_at timestamptz,
  merged_into_customer_id uuid,
  origin text NOT NULL DEFAULT 'native',
  origin_source text,
  import_job_id uuid,
  version int NOT NULL DEFAULT 1,
  archived_at timestamptz,
  deleted_at timestamptz,
  search tsvector GENERATED ALWAYS AS (to_tsvector('simple', name || ' ' || coalesce(description_text, ''))) STORED,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  no_external_translation boolean NOT NULL DEFAULT false,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (char_length(name) BETWEEN 1 AND 200),
  CHECK (slug ~ '^[a-z0-9][a-z0-9-]{0,79}$'),
  CHECK (status IN ('prospect', 'active', 'churned', 'archived')),
  CHECK (visibility_mode IN ('org', 'own')),
  CHECK (assignee_display IN ('names', 'team', 'hidden')),
  CHECK (health_score BETWEEN 0 AND 100),
  CHECK (health_band IN ('good', 'watch', 'at_risk')),
  CHECK (origin IN ('native', 'imported', 'synced')),
  CHECK ((arr_cents IS NULL) = (currency IS NULL)),
  CHECK (contract_end IS NULL OR contract_start IS NULL OR contract_end >= contract_start),
  CHECK (visibility_filter_version >= 0),
  CHECK (version >= 1),
  CHECK (open_issue_count >= 0 AND breached_open_count >= 0),
  CONSTRAINT fk_customers_hide_label_id FOREIGN KEY (workspace_id, hide_label_id) REFERENCES labels (workspace_id, id),
  CONSTRAINT fk_customers_logo_file_id FOREIGN KEY (workspace_id, logo_file_id) REFERENCES files (workspace_id, id),
  CONSTRAINT fk_customers_merged_into_customer_id FOREIGN KEY (workspace_id, merged_into_customer_id) REFERENCES customers (workspace_id, id) ON DELETE SET NULL (merged_into_customer_id),
  CONSTRAINT fk_customers_sla_policy_id FOREIGN KEY (workspace_id, sla_policy_id) REFERENCES sla_policies (workspace_id, id) ON DELETE SET NULL (sla_policy_id),
  CONSTRAINT fk_customers_tier_id FOREIGN KEY (workspace_id, tier_id) REFERENCES customer_tiers (workspace_id, id) ON DELETE SET NULL (tier_id),
  CONSTRAINT fk_customers_organization_id FOREIGN KEY (workspace_id, organization_id) REFERENCES workspace_organizations (workspace_id, organization_id),
  CONSTRAINT fk_customers_owner_id FOREIGN KEY (owner_id) REFERENCES users (id),
  CONSTRAINT fk_customers_sla_calendar_id FOREIGN KEY (workspace_id, sla_calendar_id) REFERENCES calendars (workspace_id, id) ON DELETE SET NULL (sla_calendar_id)
);
CREATE INDEX ix_customers_tier_id ON customers (workspace_id, tier_id) WHERE deleted_at is null;
CREATE INDEX ix_customers_owner_id ON customers (workspace_id, owner_id) WHERE deleted_at is null;
CREATE INDEX ix_customers_arr_base_cents_id ON customers (workspace_id, arr_base_cents desc nulls last, id) WHERE deleted_at is null;
CREATE INDEX ix_customers_lower_name_id ON customers (workspace_id, lower(name), id) WHERE deleted_at is null and merged_into_customer_id is null;
CREATE INDEX ix_customers_status_id ON customers (workspace_id, status, id) WHERE deleted_at is null;
CREATE INDEX ix_customers_last_activity_at_id ON customers (workspace_id, last_activity_at desc nulls last, id);
CREATE INDEX ix_customers_open_issue_count_id ON customers (workspace_id, open_issue_count desc, id);
CREATE INDEX ix_customers_health_score_id ON customers (workspace_id, health_score, id);
CREATE INDEX ix_customers_hide_label_id ON customers (workspace_id, hide_label_id) WHERE hide_label_id IS NOT NULL;
CREATE INDEX ix_customers_import_job_id ON customers (workspace_id, import_job_id) WHERE import_job_id IS NOT NULL;
CREATE INDEX ix_customers_logo_file_id ON customers (workspace_id, logo_file_id) WHERE logo_file_id IS NOT NULL;
CREATE INDEX ix_customers_merged_into_customer_id ON customers (workspace_id, merged_into_customer_id) WHERE merged_into_customer_id IS NOT NULL;
CREATE INDEX ix_customers_organization_id ON customers (workspace_id, organization_id) WHERE organization_id IS NOT NULL;
CREATE INDEX ix_customers_sla_policy_id ON customers (workspace_id, sla_policy_id) WHERE sla_policy_id IS NOT NULL;
CREATE UNIQUE INDEX ux_customers_slug ON customers (workspace_id, slug) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX ux_customers_name ON customers (workspace_id, lower(name)) WHERE deleted_at IS NULL AND merged_into_customer_id IS NULL;
CREATE INDEX ix_customers_search ON customers USING gin (search);
CREATE INDEX ix_customers_name_trgm ON customers USING gin (name gin_trgm_ops);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON customers FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE customer_health_configs (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  is_enabled boolean NOT NULL DEFAULT false,
  window_days smallint NOT NULL DEFAULT 90,
  weights jsonb NOT NULL DEFAULT '{"schema_version":1,"open_escalations":0.30,"sla_breaches":0.30,"csat":0.25,"ticket_volume_trend":0.15}',
  bands jsonb NOT NULL DEFAULT '{"healthy_min":70,"watch_min":40}',
  signal_params jsonb NOT NULL DEFAULT '{"v":1,"open_escalations":{"bad_at":5},"sla_breaches":{"bad_at":10},"csat":{"min_responses":3},"ticket_volume_trend":{"bad_at":1.0}}',
  recompute_cron text NOT NULL DEFAULT '0 3 * * *',
  version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (window_days BETWEEN 7 AND 365),
  CHECK (jsonb_typeof(weights) = 'object'),
  CHECK (jsonb_typeof(bands) = 'object'),
  CHECK (version >= 1)
);
CREATE UNIQUE INDEX ux_customer_health_configs_ws ON customer_health_configs (workspace_id);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON customer_health_configs FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE customer_domains (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  customer_id uuid NOT NULL,
  domain citext NOT NULL,
  create_contacts_from_email boolean NOT NULL DEFAULT true,
  verified_at timestamptz,
  verified_by_id uuid,
  verification_token text,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (domain::text ~ '^[a-z0-9.-]+\.[a-z]{2,}$'),
  CHECK (domain::text = lower(domain::text)),
  CONSTRAINT fk_customer_domains_customer_id FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_customer_domains_verified_by_id FOREIGN KEY (verified_by_id) REFERENCES users (id)
);
CREATE UNIQUE INDEX ux_customer_domains_domain ON customer_domains (workspace_id, domain);
CREATE INDEX ix_customer_domains_customer ON customer_domains (workspace_id, customer_id);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON customer_domains FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE customer_contacts (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  customer_id uuid NOT NULL,
  user_id uuid,
  email citext NOT NULL,
  name text,
  title text,
  phone text,
  is_primary boolean NOT NULL DEFAULT false,
  is_billing_contact boolean NOT NULL DEFAULT false,
  locale text,
  source text NOT NULL DEFAULT 'manual',
  status text NOT NULL DEFAULT 'active',
  last_seen_at timestamptz,
  invited_at timestamptz,
  invitation_id uuid,
  archived_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (source IN ('manual', 'invite', 'email', 'import', 'auto_join', 'crm')),
  CHECK (status IN ('active', 'invited', 'disabled')),
  CONSTRAINT fk_customer_contacts_customer_id FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_customer_contacts_user_id FOREIGN KEY (user_id) REFERENCES users (id),
  CONSTRAINT fk_customer_contacts_locale FOREIGN KEY (locale) REFERENCES languages (code)
);
CREATE INDEX ix_customer_contacts_lower_email ON customer_contacts (workspace_id, lower(email::text));
CREATE INDEX ix_customer_contacts_customer_id ON customer_contacts (customer_id) WHERE archived_at is null;
CREATE INDEX ix_customer_contacts_user_id ON customer_contacts (user_id);
CREATE UNIQUE INDEX ux_customer_contacts_email ON customer_contacts (workspace_id, customer_id, lower(email::text)) WHERE archived_at IS NULL;
CREATE UNIQUE INDEX ux_customer_contacts_user ON customer_contacts (workspace_id, user_id) WHERE user_id IS NOT NULL AND archived_at IS NULL;
CREATE UNIQUE INDEX ux_customer_contacts_primary ON customer_contacts (workspace_id, customer_id) WHERE is_primary AND archived_at IS NULL;
CREATE INDEX ix_customer_contacts_trgm ON customer_contacts USING gin ((email::text) gin_trgm_ops, name gin_trgm_ops);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON customer_contacts FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE customer_notes (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  customer_id uuid NOT NULL,
  author_id uuid NOT NULL,
  body_json jsonb NOT NULL,
  body_text text NOT NULL,
  is_pinned boolean NOT NULL DEFAULT false,
  edited_at timestamptz,
  deleted_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_customer_notes_customer_id FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_customer_notes_author_id FOREIGN KEY (author_id) REFERENCES users (id)
);
CREATE INDEX ix_customer_notes_customer_id_is_pinned_created_at_id ON customer_notes (customer_id, is_pinned desc, created_at desc, id desc) WHERE deleted_at is null;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON customer_notes FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON customer_tiers, customers, customer_health_configs, customer_domains, customer_contacts, customer_notes FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON customer_tiers, customers, customer_health_configs, customer_domains, customer_contacts, customer_notes TO draqen_app;
