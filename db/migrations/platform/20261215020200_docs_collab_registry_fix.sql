-- +module: platform
-- +phase: expand
-- Owner: F00 (lane A), requested by F25 (unit F25-U01, F25 doc section 3.2). The seed 20260101000310 inserted docs.collab with lock_mode write_block and licensable false; 3.2 requires lock_mode hide and
-- licensable true. That file is applied and immutable, so this forward-only migration corrects the row. The sanctioned form is an upsert: definerlint recognises INSERT and refuses UPDATE of seeded data.
-- It overwrites lock_mode and licensable of the one key docs.collab and nothing else (a registry correction by the product; feature_registry has no operator write path). The other columns of the
-- VALUES row only satisfy NOT NULL and are never written on conflict. On a database without the row (not a real case) it inserts the same row with the target values. Idempotent.
-- The draqen_instance role and its SELECT on instance_health_state stay an OPEN item of the PR (the role is not in deploy/sql/draqen_roles.sql yet).
-- +goose Up
INSERT INTO feature_registry (key, kind, unit, category, default_value, aliases, lock_mode, licensable, description, enforced_in, owner_domain) VALUES
  ('docs.collab', 'boolean', NULL, 'Planning, dashboards, releases', 'false', '{}', 'hide', true, 'Live co-editing (F12 R-F12-17, F25 7.12); Enterprise includes it, other plans only through the add-on docs_collab', '{api}', '06')
ON CONFLICT (key) DO UPDATE SET lock_mode = EXCLUDED.lock_mode, licensable = EXCLUDED.licensable;
