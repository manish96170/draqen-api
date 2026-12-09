-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, step 15). identity.user_reference_columns, the registry of data-model 01 section 11, seeded with the user reference columns of domain 01
-- (section 11.3). The other domains add their rows in their own base migrations (11.2). identity.reassign_user and identity.verify_no_user_refs are NOT created: they
-- walk the registry with dynamic SQL, which migrationlint refuses in function bodies (no EXECUTE), so they need an owner decision on their shape (question in the PR).
-- The F02-02 rows (access_review_items.user_id and decided_by_id) arrive with their table. The registry has no tenant data: draqen_app only reads it.
-- +goose Up

CREATE TABLE identity.user_reference_columns (
  table_name text NOT NULL,
  column_name text NOT NULL,
  kind text NOT NULL CHECK (kind IN ('subject', 'ownership', 'authorship', 'credential', 'attribution', 'pii')),
  polymorphic_type_column text,
  polymorphic_type_value text,
  conflict text NOT NULL DEFAULT 'repoint' CHECK (conflict IN ('repoint', 'dedupe_keep_target', 'prefs_keep_target', 'hook', 'skip')),
  domain text NOT NULL CHECK (domain IN ('01', '02', '03', '04', '05', '06')),
  hook text,
  PRIMARY KEY (table_name, column_name),
  CHECK ((polymorphic_type_column IS NULL) = (polymorphic_type_value IS NULL))
);

INSERT INTO identity.user_reference_columns (table_name, column_name, kind, polymorphic_type_column, polymorphic_type_value, conflict, domain) VALUES
  ('workspaces', 'created_by_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('workspace_members', 'user_id', 'subject', NULL, NULL, 'dedupe_keep_target', '01'),
  ('workspace_members', 'invited_by_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('workspace_members', 'suspended_by_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('workspace_members', 'removed_by_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('users', 'merged_into_user_id', 'pii', NULL, NULL, 'skip', '01'),
  ('auth_identities', 'user_id', 'credential', NULL, NULL, 'repoint', '01'),
  ('local_credentials', 'user_id', 'credential', NULL, NULL, 'skip', '01'),
  ('user_sessions', 'user_id', 'credential', NULL, NULL, 'skip', '01'),
  ('invitations', 'invited_by_id', 'authorship', NULL, NULL, 'repoint', '01'),
  ('invitations', 'accepted_by_id', 'authorship', NULL, NULL, 'repoint', '01'),
  ('domain_join_rules', 'created_by_id', 'authorship', NULL, NULL, 'repoint', '01'),
  ('domain_join_rules', 'verified_by_id', 'authorship', NULL, NULL, 'repoint', '01'),
  ('teams', 'created_by_id', 'authorship', NULL, NULL, 'repoint', '01'),
  ('team_members', 'user_id', 'subject', NULL, NULL, 'dedupe_keep_target', '01'),
  ('team_members', 'added_by_id', 'authorship', NULL, NULL, 'repoint', '01'),
  ('team_key_aliases', 'retired_by_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('role_permissions', 'created_by_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('role_assignments', 'user_id', 'subject', 'subject_type', 'user', 'dedupe_keep_target', '01'),
  ('role_assignments', 'granted_by_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('role_assignments', 'revoked_by_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('group_members', 'user_id', 'subject', NULL, NULL, 'dedupe_keep_target', '01'),
  ('api_keys', 'owner_user_id', 'credential', NULL, NULL, 'repoint', '01'),
  ('api_keys', 'created_by_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('api_keys', 'revoked_by_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('app_users', 'created_by_id', 'authorship', NULL, NULL, 'repoint', '01'),
  ('oauth_apps', 'created_by_id', 'authorship', NULL, NULL, 'repoint', '01'),
  ('oauth_apps', 'approved_by_id', 'authorship', NULL, NULL, 'repoint', '01'),
  ('oauth_grants', 'grantor_user_id', 'credential', NULL, NULL, 'dedupe_keep_target', '01'),
  ('oauth_grants', 'acting_user_id', 'credential', 'actor', 'user', 'dedupe_keep_target', '01'),
  ('instance_sessions', 'user_id', 'credential', NULL, NULL, 'skip', '01'),
  ('access_requests', 'requester_user_id', 'authorship', NULL, NULL, 'repoint', '01'),
  ('access_requests', 'decided_by_id', 'authorship', NULL, NULL, 'repoint', '01'),
  ('elevations', 'user_id', 'subject', NULL, NULL, 'repoint', '01'),
  ('elevations', 'approved_by_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('view_as_sessions', 'admin_user_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('view_as_sessions', 'target_user_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('access_reviews', 'reviewer_user_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('issue_shares', 'user_id', 'subject', NULL, NULL, 'dedupe_keep_target', '01'),
  ('issue_shares', 'created_by_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('issue_shares', 'revoked_by_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('saml_certificates', 'created_by_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('instance_admins', 'user_id', 'subject', NULL, NULL, 'skip', '01'),
  ('instance_admins', 'granted_by_id', 'attribution', NULL, NULL, 'skip', '01'),
  ('organization_grants', 'granted_by_id', 'authorship', NULL, NULL, 'repoint', '01'),
  ('organization_grants', 'revoked_by_id', 'authorship', NULL, NULL, 'repoint', '01');

REVOKE ALL ON identity.user_reference_columns FROM PUBLIC;
GRANT SELECT ON identity.user_reference_columns TO draqen_app;
