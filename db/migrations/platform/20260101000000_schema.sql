-- +module: platform
-- +phase: expand
-- Owner: F00 (docs/features/F00-platform-kit.md section 3). Infrastructure tables of the platform schema: no workspace_id, no RLS.
-- The runner creates platform.schema_migrations itself before the first file (migrate.BootstrapSQL); the statements are repeated here
-- with IF NOT EXISTS so the table is part of the schema history. Grants to draqen_app and draqen_system (SELECT on app_releases only)
-- belong to the roles migration, because those roles do not exist yet on a fresh database.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS platform;

CREATE TABLE IF NOT EXISTS platform.schema_migrations (
  module text NOT NULL,
  version bigint NOT NULL,
  name text NOT NULL,
  phase text NOT NULL CHECK (phase IN ('expand','contract')),
  checksum text NOT NULL,
  release text NOT NULL,
  applied_at timestamptz NOT NULL DEFAULT now(),
  duration_ms int NOT NULL,
  dirty boolean NOT NULL DEFAULT false,
  PRIMARY KEY (module, version)
);

CREATE TABLE IF NOT EXISTS platform.app_releases (
  release text PRIMARY KEY,
  deployed_at timestamptz NOT NULL DEFAULT now(),
  git_sha text NOT NULL,
  min_compatible_release text NOT NULL
);

REVOKE ALL ON platform.schema_migrations, platform.app_releases FROM PUBLIC;
