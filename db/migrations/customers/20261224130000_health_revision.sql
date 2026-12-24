-- +module: customers
-- +phase: expand
-- Owner: F14 module (customers) (F14-U-11, F14 5.1 customer.health_changed, RULE-32)
-- health_revision: a durable monotonic counter bumped by the health job every time a customer crosses a band. customer.health_changed is keyed by it (idempotency key V), because
-- the recompute does not bump customers.version and a repeated crossing (good, watch, good) would otherwise repeat a key. A constant default: no table rewrite. Grants: the table grant of draqen_app already covers it.
-- +goose Up
ALTER TABLE customers ADD COLUMN health_revision bigint NOT NULL DEFAULT 0;
