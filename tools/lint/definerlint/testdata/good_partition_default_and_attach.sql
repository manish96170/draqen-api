-- expect: none
-- the ATTACH PARTITION form
-- +module: platform
-- +phase: expand
-- +goose Up

CREATE TABLE logs (id uuid, created_at timestamptz NOT NULL) PARTITION BY RANGE (created_at);
GRANT SELECT, INSERT ON logs TO draqen_app;
GRANT SELECT (id, created_at), UPDATE (created_at) ON logs TO draqen_system;
CREATE TABLE logs_2027_02 (LIKE logs);
ALTER TABLE logs ATTACH PARTITION logs_2027_02 FOR VALUES FROM ('2027-02-01') TO ('2027-03-01');
ALTER TABLE logs_2027_02 ENABLE ROW LEVEL SECURITY;
ALTER TABLE logs_2027_02 FORCE ROW LEVEL SECURITY;
GRANT SELECT, INSERT ON logs_2027_02 TO draqen_app;
GRANT SELECT (id, created_at), UPDATE (created_at) ON logs_2027_02 TO draqen_system;
