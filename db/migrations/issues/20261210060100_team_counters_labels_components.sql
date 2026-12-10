-- +module: issues
-- +phase: expand
-- Owner: F04 (F04-U50, data-model 02 section 11 step 002). team_counters (3.1), team_issue_counts (3.1b), labels (3.8) and components (3.10).
-- team_counters and team_issue_counts have natural keys and no id; both get a surrogate id with a gen_random_uuid() default, never read, only for the UNIQUE (workspace_id, id)
-- that migrationlint requires (the convention of the identity and config modules). The three statement triggers that maintain team_issue_counts are created with issues (next file
-- set), because they sit on that table.
-- labels: a group label (is_group) has no parent and cannot be applied; a child label needs a group parent (one level, 3.8). The unique name index treats the workspace scope
-- (team_id null) as the nil team, as the data model writes it.
-- Both counter tables are dropped with their team (ON DELETE CASCADE; 3.1 and 3.1b: they live as long as the team), so the hard purge of a team of module identity still works.
-- Grants (draqen_app only): counters are read, created and advanced (the create transaction allocates numbers, the issue triggers keep the counts); labels and components are read,
-- created, edited and deleted (label.deleted and component.deleted are audit events); team_id of a label and of a component never changes.
-- +goose Up
CREATE TABLE team_counters (
  workspace_id uuid NOT NULL,
  team_id uuid NOT NULL,
  next_number bigint NOT NULL DEFAULT 1,
  updated_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (team_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_team_counters_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) ON DELETE CASCADE,
  CHECK (next_number >= 1)
);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON team_counters FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE team_issue_counts (
  workspace_id uuid NOT NULL,
  team_id uuid NOT NULL,
  status_category text NOT NULL,
  n bigint NOT NULL DEFAULT 0,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (team_id, status_category),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_team_issue_counts_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) ON DELETE CASCADE,
  CHECK (status_category IN ('triage', 'backlog', 'unstarted', 'started', 'completed', 'canceled')),
  CHECK (n >= 0)
);

CREATE TABLE labels (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  team_id uuid,
  parent_label_id uuid,
  is_group boolean NOT NULL DEFAULT false,
  name text NOT NULL,
  name_i18n jsonb,
  color text NOT NULL DEFAULT '#6b7280',
  description text,
  is_system boolean NOT NULL DEFAULT false,
  system_key text,
  is_customer_visible boolean NOT NULL DEFAULT true,
  archived_at timestamptz,
  version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_labels_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CONSTRAINT fk_labels_parent_label_id FOREIGN KEY (workspace_id, parent_label_id) REFERENCES labels (workspace_id, id),
  CHECK (char_length(name) BETWEEN 1 AND 80),
  CHECK (is_system OR system_key IS NULL),
  CHECK (name_i18n IS NULL OR jsonb_typeof(name_i18n) = 'object'),
  CHECK (version >= 1)
);
CREATE UNIQUE INDEX ux_labels_name ON labels (workspace_id, coalesce(team_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(name)) WHERE archived_at IS NULL;
CREATE UNIQUE INDEX ux_labels_system_key ON labels (workspace_id, system_key) WHERE system_key IS NOT NULL;
CREATE INDEX ix_labels_picker ON labels (workspace_id, team_id) WHERE archived_at IS NULL;
CREATE INDEX ix_labels_parent ON labels (workspace_id, parent_label_id) WHERE parent_label_id IS NOT NULL;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON labels FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE FUNCTION issues.trg_labels_guard() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NEW.parent_label_id IS NOT NULL THEN
    IF NEW.is_group THEN
      RAISE EXCEPTION 'a group label cannot have a parent' USING ERRCODE = '23514';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM public.labels p WHERE p.workspace_id = NEW.workspace_id AND p.id = NEW.parent_label_id AND p.is_group AND p.parent_label_id IS NULL) THEN
      RAISE EXCEPTION 'the parent of a label must be a group label' USING ERRCODE = '23514';
    END IF;
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_labels_guard BEFORE INSERT OR UPDATE OF parent_label_id, is_group ON labels FOR EACH ROW EXECUTE FUNCTION issues.trg_labels_guard();

CREATE TABLE components (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  team_id uuid NOT NULL,
  name text NOT NULL,
  description text,
  lead_id uuid,
  default_assignee_id uuid,
  archived_at timestamptz,
  version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_components_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CONSTRAINT fk_components_lead_id FOREIGN KEY (workspace_id, lead_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_components_default_assignee_id FOREIGN KEY (workspace_id, default_assignee_id) REFERENCES workspace_members (workspace_id, user_id),
  CHECK (version >= 1)
);
CREATE UNIQUE INDEX ux_components_name ON components (team_id, lower(name)) WHERE archived_at IS NULL;
CREATE INDEX ix_components_team ON components (workspace_id, team_id) WHERE archived_at IS NULL;
CREATE INDEX ix_components_lead_id ON components (workspace_id, lead_id) WHERE lead_id IS NOT NULL;
CREATE INDEX ix_components_default_assignee_id ON components (workspace_id, default_assignee_id) WHERE default_assignee_id IS NOT NULL;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON components FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON FUNCTION issues.trg_labels_guard() FROM PUBLIC;
REVOKE ALL ON team_counters, team_issue_counts, labels, components FROM PUBLIC;
GRANT SELECT, INSERT ON team_counters, team_issue_counts, labels, components TO draqen_app;
GRANT UPDATE (next_number, updated_at) ON team_counters TO draqen_app;
GRANT UPDATE (n) ON team_issue_counts TO draqen_app;
GRANT UPDATE (parent_label_id, is_group, name, name_i18n, color, description, is_customer_visible, archived_at, version, updated_at) ON labels TO draqen_app;
GRANT UPDATE (name, description, lead_id, default_assignee_id, archived_at, version, updated_at) ON components TO draqen_app;
GRANT DELETE ON labels, components TO draqen_app;
