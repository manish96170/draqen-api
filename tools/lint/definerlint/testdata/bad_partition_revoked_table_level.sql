-- expect: partition-grants
-- a table-level REVOKE on the parent also removes its column grants
-- +module: platform
-- +phase: expand
-- +goose Up

CREATE TABLE logs (id uuid, created_at timestamptz NOT NULL) PARTITION BY RANGE (created_at);
GRANT SELECT, INSERT ON logs TO draqen_app;
GRANT SELECT (id, created_at), UPDATE (created_at) ON logs TO draqen_system;
CREATE TABLE logs_2027_01 PARTITION OF logs FOR VALUES FROM ('2027-01-01') TO ('2027-02-01');
ALTER TABLE logs_2027_01 ENABLE ROW LEVEL SECURITY;
ALTER TABLE logs_2027_01 FORCE ROW LEVEL SECURITY;
GRANT SELECT, INSERT ON logs_2027_01 TO draqen_app;
GRANT SELECT (id, created_at), UPDATE (created_at) ON logs_2027_01 TO draqen_system;
REVOKE UPDATE ON logs FROM draqen_system;
