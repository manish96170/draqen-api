-- +module: customers
-- +phase: expand
-- Owner: F14 module (customers) (F14-U-09, contract RequestPatch.expected_version, RULE-23 to RULE-29)
-- customer_requests.version: the optimistic-lock counter of a request. The service bumps it on every update, soft delete and restore; a patch that sends expected_version is refused with 409 when it differs.
-- A constant default: no table rewrite, existing rows start at 1. Grants: the table grant of draqen_app already covers it.
-- +goose Up
ALTER TABLE customer_requests ADD COLUMN version bigint NOT NULL DEFAULT 1;
