-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, data-model 01 section 9 step 15, section 11). The registry identity.user_reference_columns that identity.reassign_user and
-- identity.verify_no_user_refs read (11.1): one row per user reference column of the whole schema (table_name, column_name, kind, polymorphic discriminator, conflict rule,
-- domain, hook). It is an instance registry in the identity schema (no workspace_id, no tenant data) and the one object of this unit that is not a table of the 43 in
-- db/schema.json (OPEN item of the PR). No row is created here: the registry is generated from the "User reference columns" sections of the six data-model files (11.2) by
-- the dq lint user-refs tooling, and every later base unit contributes its own rows.
-- The two functions of step 15 (reassign_user, verify_no_user_refs) are NOT created here (OPEN item of the PR): they have to run SQL built from registry rows, and migrationlint
-- bans dynamic SQL (EXECUTE) in function bodies, so they need an owner decision on how that rule applies to this contract (F02-21 depends on them).
-- Grants: draqen_app and draqen_worker read the registry; nobody writes it at run time.
-- +goose Up
CREATE TABLE identity.user_reference_columns (
  table_name text NOT NULL,
  column_name text NOT NULL,
  kind text NOT NULL,
  polymorphic_type_column text,
  polymorphic_type_value text,
  conflict text NOT NULL DEFAULT 'repoint',
  domain text NOT NULL,
  hook text,
  UNIQUE NULLS NOT DISTINCT (table_name, column_name, polymorphic_type_value),
  CHECK (kind IN ('subject', 'ownership', 'authorship', 'credential', 'attribution', 'pii')),
  CHECK (conflict IN ('dedupe_keep_target', 'repoint', 'prefs_keep_target', 'hook')),
  CHECK (domain IN ('01', '02', '03', '04', '05', '06')),
  CHECK ((polymorphic_type_column IS NULL) = (polymorphic_type_value IS NULL)),
  CHECK (conflict <> 'hook' OR hook IS NOT NULL)
);

REVOKE ALL ON identity.user_reference_columns FROM PUBLIC;
GRANT SELECT ON identity.user_reference_columns TO draqen_app, draqen_worker;
