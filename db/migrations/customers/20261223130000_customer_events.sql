-- +module: customers
-- +phase: expand
-- Owner: F14 module (customers) (F14-U-05, F14 3.1 and 4.3 listCustomerActivity)
-- customer_events: the Activity tab store named by the event catalogue (store `customer_events`). One row per customer.* event, keyed by the event id so a redelivered event is a
-- no-op insert; no foreign key to customers (events outlive the row they describe, like planning_events). Not partitioned: a per-customer feed read by (customer_id, created_at desc,
-- id desc); retention is its own job. The writer is an outbox consumer (another unit); the API only reads. The payload is the event payload, which never carries a financial value (F14 6.4).
-- Internal only: the restrictive member_type_guard allows app.member_type = 'internal'. Grants (draqen_app only): SELECT and INSERT; the feed is append-only.
-- +goose Up
CREATE TABLE customer_events (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  customer_id uuid NOT NULL,
  event_type text NOT NULL,
  actor_type text NOT NULL CHECK (actor_type IN ('user', 'api_key', 'app', 'rule', 'loop', 'integration', 'sync', 'import', 'system', 'share_link')),
  actor_id uuid,
  payload jsonb NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (pg_column_size(payload) < 16384)
);
CREATE INDEX ix_customer_events_feed ON customer_events (workspace_id, customer_id, created_at DESC, id DESC);

ALTER TABLE customer_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_events FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON customer_events USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE POLICY member_type_guard ON customer_events AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal');

REVOKE ALL ON customer_events FROM PUBLIC;
GRANT SELECT, INSERT ON customer_events TO draqen_app;
