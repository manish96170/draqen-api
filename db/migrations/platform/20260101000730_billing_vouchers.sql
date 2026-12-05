-- +module: platform
-- +phase: expand
-- Owner: F00 (U112). The seven billing and voucher tables of data-model 06 sections 13.11 to 13.17: vouchers, voucher_redemptions, workspace_discounts,
-- seat_snapshots, billing_events, subscriptions, invoices. Additive: nothing existing is altered.
-- vouchers is an INSTANCE table (no workspace_id, no RLS, 13.11): tenants never SELECT it (codes must not be enumerable); nothing is granted to any role, the
-- instance-admin writes and the SECURITY DEFINER billing.redeem_voucher and billing.preview_voucher belong to the billing unit (OPEN). The other six are tenant
-- tables: ENABLE and FORCE RLS with the DEC-1 ws_isolation policy and UNIQUE (workspace_id, id). Ids have no default: callers supply UUIDv7. seat_snapshots
-- (PK workspace_id, day) gets a surrogate id with a gen_random_uuid() default, never read, only for the UNIQUE (workspace_id, id) that migrationlint requires
-- (same open convention question as U81 and U105).
-- The tenant app role only READS voucher_redemptions, workspace_discounts, seat_snapshots, billing_events, subscriptions and invoices: the data model says
-- "written by billing.redeem_voucher", "writes draqen_system / instance admin", "No tenant writes at all" and "written only by the provider webhook handler" and
-- RLS-STD "(select; billing.read)". The writing roles and their definer functions or system policies are left to the billing unit (OPEN).
-- Foreign keys. In docs ddl 06 none of these seven tables has a foreign key line; data-model 13 lists them (and schema.json extracts them): the ones whose target
-- exists here or already on main are created (voucher_redemptions -> vouchers, the voucher_redemptions <-> workspace_discounts pair, subscriptions.plan_key ->
-- plans(key), invoices -> subscriptions); the model/DDL difference is an OPEN item of the PR. users(id) (vouchers.created_by_id, voucher_redemptions.redeemed_by_id)
-- and workspaces(id) are added by the identity base unit (F02-48) (rule of db/migrations-order.md). The model's third FK of managed_secrets (a duplicate to "versions") is
-- not created.
-- Not decided here (OPEN): the trigger that checks vouchers.plan_keys against plans (13.11); vouchers.code is text with an upper-case CHECK and a unique index
-- instead of citext (no migration installs the citext extension); vouchers.valid_to has no default (the model default now() would fail the valid_to > valid_from
-- check); seat_snapshots.created_at gets DEFAULT now() (the model gives none).
-- +goose Up

CREATE TABLE vouchers (
  id uuid NOT NULL,
  code text NOT NULL CHECK (code ~ '^[A-Z0-9-]{6,32}$'),
  kind text NOT NULL CHECK (kind IN ('percent', 'amount', 'free_months')),
  value numeric(12,2) NOT NULL CHECK (value > 0),
  currency text CHECK (currency ~ '^[A-Z]{3}$'),
  scope text NOT NULL CHECK (scope IN ('plan', 'seats', 'workspace')),
  plan_keys text[] NOT NULL DEFAULT '{}',
  duration_months int CHECK (duration_months >= 1),
  max_redemptions int CHECK (max_redemptions >= 1),
  redeemed_count int NOT NULL DEFAULT 0 CHECK (redeemed_count >= 0),
  valid_from timestamptz NOT NULL DEFAULT now(),
  valid_to timestamptz,
  program text NOT NULL DEFAULT 'custom' CHECK (program IN ('education', 'nonprofit', 'startup', 'custom')),
  active boolean NOT NULL DEFAULT true,
  notes text,
  created_by_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  PRIMARY KEY (id),
  UNIQUE (code),
  CHECK (kind <> 'amount' OR currency IS NOT NULL),
  CHECK (kind <> 'percent' OR value BETWEEN 1 AND 100),
  CHECK (kind <> 'free_months' OR value = trunc(value)),
  CHECK (valid_to IS NULL OR valid_to > valid_from),
  CHECK (max_redemptions IS NULL OR redeemed_count <= max_redemptions)
);
CREATE INDEX ix_vouchers_active ON vouchers (active, valid_to);

CREATE TABLE voucher_redemptions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  voucher_id uuid NOT NULL REFERENCES vouchers (id),
  redeemed_by_id uuid NOT NULL,
  redeemed_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz,
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'expired', 'revoked')),
  discount_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (voucher_id, workspace_id)
);
CREATE INDEX ix_voucher_redemptions_status ON voucher_redemptions (workspace_id, status);
CREATE INDEX ix_voucher_redemptions_expiry ON voucher_redemptions (expires_at) WHERE status = 'active';
CREATE INDEX ix_voucher_redemptions_discount_id ON voucher_redemptions (workspace_id, discount_id) WHERE discount_id IS NOT NULL;

CREATE TABLE workspace_discounts (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  source text NOT NULL CHECK (source IN ('voucher', 'manual')),
  voucher_redemption_id uuid,
  kind text NOT NULL CHECK (kind IN ('percent', 'amount', 'free_months')),
  value numeric(12,2) NOT NULL CHECK (value > 0),
  currency text CHECK (currency ~ '^[A-Z]{3}$'),
  scope text NOT NULL CHECK (scope IN ('plan', 'seats', 'workspace')),
  plan_keys text[] NOT NULL DEFAULT '{}',
  starts_at timestamptz NOT NULL,
  ends_at timestamptz,
  reason text,
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'api_key', 'app', 'rule', 'loop', 'integration', 'sync', 'import', 'system', 'share_link')),
  created_by_id uuid,
  ended_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  CHECK (source = 'voucher' OR voucher_redemption_id IS NULL),
  CHECK (source <> 'voucher' OR voucher_redemption_id IS NOT NULL),
  CHECK (kind <> 'amount' OR currency IS NOT NULL),
  CHECK (kind <> 'percent' OR value BETWEEN 1 AND 100),
  CHECK (ends_at IS NULL OR ends_at > starts_at),
  FOREIGN KEY (workspace_id, voucher_redemption_id) REFERENCES voucher_redemptions (workspace_id, id)
);
CREATE INDEX ix_workspace_discounts_window ON workspace_discounts (workspace_id, starts_at, ends_at);
CREATE INDEX ix_workspace_discounts_expiry ON workspace_discounts (ends_at) WHERE ended_at IS NULL;
CREATE INDEX ix_workspace_discounts_voucher_redemption_id ON workspace_discounts (workspace_id, voucher_redemption_id) WHERE voucher_redemption_id IS NOT NULL;

ALTER TABLE voucher_redemptions ADD CONSTRAINT fk_voucher_redemptions_discount_id FOREIGN KEY (workspace_id, discount_id) REFERENCES workspace_discounts (workspace_id, id);

CREATE TABLE seat_snapshots (
  workspace_id uuid NOT NULL,
  day date NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  internal_count int NOT NULL CHECK (internal_count >= 0),
  customer_count int NOT NULL CHECK (customer_count >= 0),
  guest_count int NOT NULL CHECK (guest_count >= 0),
  suspended_count int NOT NULL CHECK (suspended_count >= 0),
  excluded_count int NOT NULL CHECK (excluded_count >= 0),
  billable_seats numeric(10,2) NOT NULL CHECK (billable_seats >= 0),
  seat_policy text NOT NULL CHECK (seat_policy IN ('all_active_humans', 'internal_only', 'weighted')),
  seat_weights jsonb,
  peak_billable_seats numeric(10,2) NOT NULL CHECK (peak_billable_seats >= 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, day),
  UNIQUE (workspace_id, id)
);

CREATE TABLE billing_events (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  kind text NOT NULL CHECK (kind IN ('seat_added', 'seat_removed', 'seat_suspended', 'seat_reactivated', 'policy_changed', 'plan_changed',
    'trueup_computed', 'trueup_applied', 'discount_applied', 'discount_ended', 'payment_succeeded', 'payment_failed')),
  occurred_at timestamptz NOT NULL,
  user_id uuid,
  member_type text,
  delta_seats numeric(10,2) NOT NULL,
  seats_after numeric(10,2) NOT NULL,
  plan_key text NOT NULL,
  unit_price_cents int,
  currency text,
  proration_fraction numeric(7,6) CHECK (proration_fraction BETWEEN 0 AND 1),
  amount_cents bigint,
  period_start date,
  period_end date,
  status text NOT NULL CHECK (status IN ('pending', 'applied', 'skipped', 'failed')),
  external_ref text,
  source_event_id uuid,
  idempotency_key text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, idempotency_key)
);
CREATE INDEX ix_billing_events_occurred ON billing_events (workspace_id, occurred_at DESC);
CREATE INDEX ix_billing_events_pending ON billing_events (workspace_id, status) WHERE status = 'pending';

CREATE TABLE subscriptions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  billing_provider text NOT NULL CHECK (billing_provider IN ('stripe', 'paddle', 'manual')),
  external_customer_id text NOT NULL,
  external_subscription_id text NOT NULL,
  status text NOT NULL CHECK (status IN ('incomplete', 'trialing', 'active', 'past_due', 'paused', 'canceled')),
  plan_key text NOT NULL REFERENCES plans (key),
  interval text NOT NULL CHECK (interval IN ('month', 'year')),
  seats int NOT NULL CHECK (seats >= 0),
  unit_price_cents int NOT NULL CHECK (unit_price_cents >= 0),
  currency text NOT NULL,
  period_start timestamptz NOT NULL,
  period_end timestamptz NOT NULL,
  cancel_at_period_end boolean NOT NULL DEFAULT false,
  trial_end timestamptz,
  discount_ref text,
  last_synced_at timestamptz NOT NULL,
  provider_payload jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (billing_provider, external_subscription_id)
);
CREATE UNIQUE INDEX ux_subscriptions_live ON subscriptions (workspace_id) WHERE status <> 'canceled';
CREATE INDEX ix_subscriptions_plan_key ON subscriptions (plan_key);

CREATE TABLE invoices (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  subscription_id uuid NOT NULL,
  external_invoice_id text NOT NULL,
  number text,
  status text NOT NULL CHECK (status IN ('draft', 'open', 'paid', 'void', 'uncollectible')),
  currency text NOT NULL,
  subtotal_cents bigint NOT NULL,
  discount_cents bigint NOT NULL DEFAULT 0,
  tax_cents bigint NOT NULL DEFAULT 0,
  total_cents bigint NOT NULL,
  amount_paid_cents bigint NOT NULL DEFAULT 0,
  period_start date,
  period_end date,
  issued_at timestamptz,
  due_at timestamptz,
  paid_at timestamptz,
  hosted_invoice_url text,
  pdf_url text,
  lines jsonb NOT NULL DEFAULT '{}'::jsonb,
  mirrored_at timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (subscription_id, external_invoice_id),
  FOREIGN KEY (workspace_id, subscription_id) REFERENCES subscriptions (workspace_id, id)
);
CREATE INDEX ix_invoices_issued ON invoices (workspace_id, issued_at DESC);

ALTER TABLE voucher_redemptions ENABLE ROW LEVEL SECURITY;
ALTER TABLE voucher_redemptions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON voucher_redemptions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE workspace_discounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_discounts FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON workspace_discounts USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE seat_snapshots ENABLE ROW LEVEL SECURITY;
ALTER TABLE seat_snapshots FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON seat_snapshots USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE billing_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE billing_events FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON billing_events USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE subscriptions ENABLE ROW LEVEL SECURITY;
ALTER TABLE subscriptions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON subscriptions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE invoices ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoices FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON invoices USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE OR REPLACE FUNCTION set_updated_at() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END
$f$;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON vouchers FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON voucher_redemptions FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON workspace_discounts FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON billing_events FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON subscriptions FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON invoices FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON vouchers, voucher_redemptions, workspace_discounts, seat_snapshots, billing_events, subscriptions, invoices FROM PUBLIC;
REVOKE ALL ON FUNCTION set_updated_at() FROM PUBLIC;

GRANT SELECT ON voucher_redemptions, workspace_discounts, seat_snapshots, billing_events, subscriptions, invoices TO draqen_app;
