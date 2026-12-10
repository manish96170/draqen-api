-- +module: issues
-- +phase: expand
-- Owner: F04 (F04-U50, data-model 02 section 11 step 007). issue_text_versions (3.25), issue_undo_entries (3.26), issue_drafts (3.22, GA), issue_templates (3.23, GA),
-- issue_merges (3.26a, GA) and external_refs (3.27, with field_hashes of step 015).
-- Foreign keys NOT created here (a later module adds each NOT VALID, then VALIDATE): external_refs.connector_id (sync connectors) and external_refs.import_job_id (import jobs).
-- issue_undo_entries.issue_id and issue_undo_entries.actor_id have no foreign key: an entry survives the purge of its issue and lives 24 hours (3.26). external_refs has no key on
-- entity_id (polymorphic, 3.27).
-- Triggers: issue_drafts.expires_at is extended by 30 days on every update (3.22). issue_templates are archived, not deleted (a template may still be the default_template_id of a
-- team_issue_types row, 3.23); the data model gives unique(workspace_id, id) here as the target of that key (added by the cross-domain file).
-- Grants (draqen_app only): text versions are read, created and deleted (the thinning job); undo entries are read, created, consumed and deleted (issues.expire_undo); drafts are read,
-- created, edited and deleted; templates are never deleted (archive); merge rows are deleted only by the purge of their issues (both keys are RESTRICT, 3.26a); external references are read, created, edited and deleted.
-- +goose Up
CREATE TABLE issue_text_versions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  field text NOT NULL,
  seq int NOT NULL,
  body_json jsonb,
  editor_type text,
  editor_id uuid,
  reason text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (issue_id, field, seq),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_text_versions_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CHECK (field IN ('description', 'acceptance_criteria', 'resolution_notes')),
  CHECK (reason IN ('edit', 'restore', 'import', 'sync'))
);
CREATE INDEX ix_issue_text_versions_history ON issue_text_versions (issue_id, field, created_at DESC);

CREATE TABLE issue_undo_entries (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  change_group_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  actor_id uuid NOT NULL,
  op text NOT NULL,
  before jsonb NOT NULL,
  expires_at timestamptz NOT NULL DEFAULT now() + interval '24 hours',
  consumed_at timestamptz,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (op IN ('delete', 'archive', 'move', 'status', 'priority', 'assignee', 'merge', 'security_level', 'bulk_update'))
);
CREATE INDEX ix_issue_undo_entries_actor ON issue_undo_entries (actor_id, expires_at DESC) WHERE consumed_at IS NULL;
CREATE INDEX ix_issue_undo_entries_change_group ON issue_undo_entries (change_group_id);
CREATE INDEX ix_issue_undo_entries_expiry ON issue_undo_entries (expires_at);

CREATE TABLE issue_drafts (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  user_id uuid NOT NULL,
  team_id uuid,
  instance_id uuid NOT NULL,
  payload jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL DEFAULT now() + interval '30 days',
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (user_id, instance_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_drafts_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_issue_drafts_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CHECK (pg_column_size(payload) < 262144)
);
CREATE INDEX ix_issue_drafts_resume ON issue_drafts (user_id, updated_at DESC);
CREATE INDEX ix_issue_drafts_expiry ON issue_drafts (expires_at);
CREATE INDEX ix_issue_drafts_team_id ON issue_drafts (workspace_id, team_id) WHERE team_id IS NOT NULL;

CREATE FUNCTION issues.trg_drafts_touch() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  NEW.updated_at := now();
  NEW.expires_at := now() + interval '30 days';
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_drafts_touch BEFORE UPDATE ON issue_drafts FOR EACH ROW EXECUTE FUNCTION issues.trg_drafts_touch();

CREATE TABLE issue_templates (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  team_id uuid,
  issue_type_id uuid,
  owner_id uuid,
  name text NOT NULL,
  description text,
  is_default_for_type boolean NOT NULL DEFAULT false,
  payload jsonb NOT NULL,
  sort_key text COLLATE "C" NOT NULL,
  archived_at timestamptz,
  version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_templates_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CONSTRAINT fk_issue_templates_issue_type_id FOREIGN KEY (workspace_id, issue_type_id) REFERENCES issue_types (workspace_id, id),
  CONSTRAINT fk_issue_templates_owner_id FOREIGN KEY (workspace_id, owner_id) REFERENCES workspace_members (workspace_id, user_id),
  CHECK (version >= 1)
);
CREATE UNIQUE INDEX ux_issue_templates_default ON issue_templates (coalesce(team_id, '00000000-0000-0000-0000-000000000000'::uuid), issue_type_id) WHERE is_default_for_type AND owner_id IS NULL AND archived_at IS NULL;
CREATE UNIQUE INDEX ux_issue_templates_name ON issue_templates (workspace_id, coalesce(team_id, '00000000-0000-0000-0000-000000000000'::uuid), coalesce(issue_type_id, '00000000-0000-0000-0000-000000000000'::uuid),
  coalesce(owner_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(name)) WHERE archived_at IS NULL;
CREATE INDEX ix_issue_templates_picker ON issue_templates (workspace_id, team_id, issue_type_id) WHERE archived_at IS NULL;
CREATE INDEX ix_issue_templates_issue_type_id ON issue_templates (workspace_id, issue_type_id) WHERE issue_type_id IS NOT NULL;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON issue_templates FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE issue_merges (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  source_issue_id uuid NOT NULL,
  target_issue_id uuid NOT NULL,
  change_group_id uuid NOT NULL,
  moved jsonb NOT NULL,
  cross_domain jsonb NOT NULL DEFAULT '{}',
  merged_by_id uuid NOT NULL,
  undo_until timestamptz NOT NULL,
  undone_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_merges_source_issue_id FOREIGN KEY (workspace_id, source_issue_id) REFERENCES issues (workspace_id, id) ON DELETE RESTRICT,
  CONSTRAINT fk_issue_merges_target_issue_id FOREIGN KEY (workspace_id, target_issue_id) REFERENCES issues (workspace_id, id),
  CONSTRAINT fk_issue_merges_merged_by_id FOREIGN KEY (workspace_id, merged_by_id) REFERENCES workspace_members (workspace_id, user_id),
  CHECK (source_issue_id <> target_issue_id)
);
CREATE UNIQUE INDEX ux_issue_merges_source ON issue_merges (source_issue_id) WHERE undone_at IS NULL;
CREATE INDEX ix_issue_merges_target ON issue_merges (target_issue_id, created_at DESC);
CREATE INDEX ix_issue_merges_undo ON issue_merges (workspace_id, undo_until) WHERE undone_at IS NULL;
CREATE INDEX ix_issue_merges_merged_by_id ON issue_merges (workspace_id, merged_by_id);

CREATE TABLE external_refs (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  entity_type text NOT NULL,
  entity_id uuid NOT NULL,
  kind text NOT NULL DEFAULT 'origin',
  source text NOT NULL,
  external_id text NOT NULL,
  external_key text,
  external_url text,
  connector_id uuid,
  import_job_id uuid,
  external_updated_at timestamptz,
  last_synced_at timestamptz,
  last_synced_hash bytea,
  sync_origin_tag text,
  field_hashes jsonb,
  redirect_until timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (entity_type IN ('issue', 'comment', 'attachment', 'worklog', 'label', 'component', 'issue_type', 'project', 'milestone', 'cycle', 'customer', 'customer_contact', 'customer_request', 'user',
    'release', 'document', 'kb_article')),
  CHECK (kind IN ('origin', 'link', 'old_key', 'slug')),
  CHECK (pg_column_size(field_hashes) <= 4096)
);
CREATE UNIQUE INDEX ux_external_refs_origin ON external_refs (workspace_id, source, entity_type, external_id) WHERE kind IN ('origin', 'link');
CREATE UNIQUE INDEX ux_external_refs_old_key ON external_refs (workspace_id, external_id) WHERE kind = 'old_key';
CREATE UNIQUE INDEX ux_external_refs_slug ON external_refs (workspace_id, entity_type, external_id) WHERE kind = 'slug';
CREATE INDEX ix_external_refs_entity ON external_refs (entity_type, entity_id);
CREATE INDEX ix_external_refs_key ON external_refs (workspace_id, source, external_key) WHERE external_key IS NOT NULL;
CREATE INDEX ix_external_refs_import_job ON external_refs (import_job_id) WHERE import_job_id IS NOT NULL;
CREATE INDEX ix_external_refs_connector ON external_refs (connector_id, last_synced_at) WHERE connector_id IS NOT NULL;
CREATE INDEX ix_external_refs_scan ON external_refs (workspace_id, source, entity_type, external_updated_at) WHERE kind IN ('origin', 'link');
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON external_refs FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON FUNCTION issues.trg_drafts_touch() FROM PUBLIC;
REVOKE ALL ON issue_text_versions, issue_undo_entries, issue_drafts, issue_templates, issue_merges, external_refs FROM PUBLIC;
GRANT SELECT, INSERT ON issue_text_versions, issue_undo_entries, issue_drafts, issue_templates, issue_merges, external_refs TO draqen_app;
GRANT DELETE ON issue_text_versions, issue_undo_entries, issue_drafts, issue_merges, external_refs TO draqen_app;
GRANT UPDATE (consumed_at) ON issue_undo_entries TO draqen_app;
GRANT UPDATE (team_id, payload, updated_at, expires_at) ON issue_drafts TO draqen_app;
GRANT UPDATE (team_id, issue_type_id, owner_id, name, description, is_default_for_type, payload, sort_key, archived_at, version, updated_at) ON issue_templates TO draqen_app;
GRANT UPDATE (cross_domain, undone_at) ON issue_merges TO draqen_app;
GRANT UPDATE (external_id, external_key, external_url, connector_id, external_updated_at, last_synced_at, last_synced_hash, sync_origin_tag, field_hashes, redirect_until, updated_at) ON external_refs TO draqen_app;
