-- +module: issues
-- +phase: expand
-- Owner: F04 (F04-U50, data-model 02 section 11 step 004). issue_assignees (3.7), issue_labels (3.9), issue_components (3.11), issue_relations (3.12), issue_subscribers (3.13)
-- and checklist_items (3.20), with the triggers the data model puts on them.
-- Surrogate keys: issue_assignees, issue_labels, issue_components and issue_subscribers have natural keys and no id; each gets id with a gen_random_uuid() default, never read,
-- only for UNIQUE (workspace_id, id) (the convention of the identity and config modules).
-- Triggers: issues.trg_assignee_first makes the first assignee of an issue primary; issues.trg_assignees_after promotes the oldest remaining assignee when the primary is removed and
-- writes issues.assignee_id (the primary, or NULL) so the mirror column is written only from here; the deferred constraint trigger issues.trg_assignee_one_primary refuses a commit in
-- which an issue has assignees but not exactly one primary (3.7). issue_labels: the label is workspace-wide or of the issue's team, not a group, and not archived (an import row,
-- created_by_type 'import', may use an archived label). issue_components: the component belongs to the issue's team.
-- Grants (draqen_app only): assignees, labels, components, relations, subscribers and checklist items are read, created and deleted; edited columns are granted by name
-- (the assignee primary flag, the subscriber state and source, the checklist item content).
-- +goose Up
CREATE TABLE issue_assignees (
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  user_id uuid NOT NULL,
  is_primary boolean NOT NULL DEFAULT false,
  added_at timestamptz NOT NULL DEFAULT now(),
  added_by_type text,
  added_by_id uuid,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (issue_id, user_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_assignees_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_assignees_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id)
);
CREATE UNIQUE INDEX ux_issue_assignees_primary ON issue_assignees (issue_id) WHERE is_primary;
CREATE INDEX ix_issue_assignees_user ON issue_assignees (workspace_id, user_id, issue_id);

CREATE FUNCTION issues.trg_assignee_first() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NOT NEW.is_primary AND NOT EXISTS (SELECT 1 FROM public.issue_assignees a WHERE a.issue_id = NEW.issue_id) THEN
    NEW.is_primary := true;
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_assignee_first BEFORE INSERT ON issue_assignees FOR EACH ROW EXECUTE FUNCTION issues.trg_assignee_first();

CREATE FUNCTION issues.trg_assignees_after() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_ws uuid := coalesce(NEW.workspace_id, OLD.workspace_id);
  v_issue uuid := coalesce(NEW.issue_id, OLD.issue_id);
BEGIN
  IF TG_OP = 'DELETE' AND OLD.is_primary AND NOT EXISTS (SELECT 1 FROM public.issue_assignees a WHERE a.issue_id = v_issue AND a.is_primary) THEN
    UPDATE public.issue_assignees SET is_primary = true
      WHERE (issue_id, user_id) = (SELECT a.issue_id, a.user_id FROM public.issue_assignees a WHERE a.issue_id = v_issue ORDER BY a.added_at, a.user_id LIMIT 1);
  END IF;
  UPDATE public.issues i SET assignee_id = (SELECT a.user_id FROM public.issue_assignees a WHERE a.issue_id = v_issue AND a.is_primary)
    WHERE i.workspace_id = v_ws AND i.id = v_issue
      AND i.assignee_id IS DISTINCT FROM (SELECT a.user_id FROM public.issue_assignees a WHERE a.issue_id = v_issue AND a.is_primary);
  RETURN NULL;
END
$f$;
CREATE TRIGGER trg_assignees_after AFTER INSERT OR UPDATE OF is_primary, user_id OR DELETE ON issue_assignees FOR EACH ROW EXECUTE FUNCTION issues.trg_assignees_after();

CREATE FUNCTION issues.trg_assignee_one_primary() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_issue uuid := coalesce(NEW.issue_id, OLD.issue_id);
  v_total int;
  v_primary int;
BEGIN
  SELECT count(*), count(*) FILTER (WHERE a.is_primary) INTO v_total, v_primary FROM public.issue_assignees a WHERE a.issue_id = v_issue;
  IF v_total > 0 AND v_primary <> 1 THEN
    RAISE EXCEPTION 'issue % has % assignees and % primary', v_issue, v_total, v_primary USING ERRCODE = '23514';
  END IF;
  RETURN NULL;
END
$f$;
CREATE CONSTRAINT TRIGGER trg_assignee_one_primary AFTER INSERT OR UPDATE OF is_primary OR DELETE ON issue_assignees DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION issues.trg_assignee_one_primary();

CREATE TABLE issue_labels (
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  label_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  created_by_type text,
  created_by_id uuid,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (issue_id, label_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_labels_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_labels_label_id FOREIGN KEY (workspace_id, label_id) REFERENCES labels (workspace_id, id) ON DELETE RESTRICT
);
CREATE INDEX ix_issue_labels_label ON issue_labels (workspace_id, label_id, issue_id);

CREATE FUNCTION issues.trg_issue_labels_guard() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_label record;
  v_team uuid;
BEGIN
  SELECT l.team_id, l.is_group, l.archived_at INTO v_label FROM public.labels l WHERE l.workspace_id = NEW.workspace_id AND l.id = NEW.label_id;
  SELECT i.team_id INTO v_team FROM public.issues i WHERE i.workspace_id = NEW.workspace_id AND i.id = NEW.issue_id;
  IF NOT FOUND OR v_label IS NULL THEN
    RETURN NEW;
  END IF;
  IF v_label.team_id IS NOT NULL AND v_label.team_id <> v_team THEN
    RAISE EXCEPTION 'label % belongs to another team', NEW.label_id USING ERRCODE = '23514';
  END IF;
  IF v_label.is_group THEN
    RAISE EXCEPTION 'label % is a group and cannot be applied', NEW.label_id USING ERRCODE = '23514';
  END IF;
  IF v_label.archived_at IS NOT NULL AND NEW.created_by_type IS DISTINCT FROM 'import' THEN
    RAISE EXCEPTION 'label % is archived', NEW.label_id USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_issue_labels_guard BEFORE INSERT ON issue_labels FOR EACH ROW EXECUTE FUNCTION issues.trg_issue_labels_guard();

CREATE TABLE issue_components (
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  component_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (issue_id, component_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_components_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_components_component_id FOREIGN KEY (workspace_id, component_id) REFERENCES components (workspace_id, id) ON DELETE RESTRICT
);
CREATE INDEX ix_issue_components_component ON issue_components (workspace_id, component_id, issue_id);

CREATE FUNCTION issues.trg_issue_components_guard() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF EXISTS (SELECT 1 FROM public.components c JOIN public.issues i ON i.workspace_id = c.workspace_id AND i.id = NEW.issue_id
      WHERE c.workspace_id = NEW.workspace_id AND c.id = NEW.component_id AND c.team_id <> i.team_id) THEN
    RAISE EXCEPTION 'component % belongs to another team', NEW.component_id USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_issue_components_guard BEFORE INSERT ON issue_components FOR EACH ROW EXECUTE FUNCTION issues.trg_issue_components_guard();

CREATE TABLE issue_relations (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  related_issue_id uuid NOT NULL,
  type text NOT NULL,
  created_by_type text NOT NULL,
  created_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (issue_id, related_issue_id, type),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_relations_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_relations_related_issue_id FOREIGN KEY (workspace_id, related_issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CHECK (type IN ('blocks', 'relates', 'duplicate')),
  CHECK (issue_id <> related_issue_id),
  CHECK (type <> 'relates' OR issue_id < related_issue_id)
);
CREATE UNIQUE INDEX ux_issue_relations_duplicate ON issue_relations (issue_id) WHERE type = 'duplicate';
CREATE INDEX ix_issue_relations_inverse ON issue_relations (workspace_id, related_issue_id, type);

CREATE TABLE issue_subscribers (
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  user_id uuid NOT NULL,
  state text NOT NULL DEFAULT 'subscribed',
  source text NOT NULL DEFAULT 'manual',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (issue_id, user_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_subscribers_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_subscribers_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  CHECK (state IN ('subscribed', 'unsubscribed')),
  CHECK (source IN ('manual', 'creator', 'assignee', 'mention', 'commenter', 'duplicate_merge', 'rule', 'api'))
);
CREATE INDEX ix_issue_subscribers_user ON issue_subscribers (workspace_id, user_id, issue_id) WHERE state = 'subscribed';
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON issue_subscribers FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE checklist_items (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  text text NOT NULL,
  is_done boolean NOT NULL DEFAULT false,
  assignee_id uuid,
  done_at timestamptz,
  done_by_id uuid,
  sort_key text COLLATE "C" NOT NULL,
  converted_issue_id uuid,
  version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_checklist_items_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_checklist_items_assignee_id FOREIGN KEY (workspace_id, assignee_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_checklist_items_done_by_id FOREIGN KEY (workspace_id, done_by_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_checklist_items_converted_issue_id FOREIGN KEY (workspace_id, converted_issue_id) REFERENCES issues (workspace_id, id) ON DELETE SET NULL (converted_issue_id),
  CHECK (char_length(text) BETWEEN 1 AND 1000),
  CHECK (version >= 1)
);
CREATE INDEX ix_checklist_items_issue ON checklist_items (workspace_id, issue_id, sort_key, id);
CREATE INDEX ix_checklist_items_converted ON checklist_items (workspace_id, converted_issue_id) WHERE converted_issue_id IS NOT NULL;
CREATE INDEX ix_checklist_items_assignee_id ON checklist_items (workspace_id, assignee_id) WHERE assignee_id IS NOT NULL;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON checklist_items FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON FUNCTION issues.trg_assignee_first(), issues.trg_assignees_after(), issues.trg_assignee_one_primary(), issues.trg_issue_labels_guard(), issues.trg_issue_components_guard() FROM PUBLIC;
REVOKE ALL ON issue_assignees, issue_labels, issue_components, issue_relations, issue_subscribers, checklist_items FROM PUBLIC;
GRANT SELECT, INSERT, DELETE ON issue_assignees, issue_labels, issue_components, issue_relations, issue_subscribers, checklist_items TO draqen_app;
GRANT UPDATE (is_primary) ON issue_assignees TO draqen_app;
GRANT UPDATE (state, source, updated_at) ON issue_subscribers TO draqen_app;
GRANT UPDATE (text, is_done, assignee_id, done_at, done_by_id, sort_key, converted_issue_id, version, updated_at) ON checklist_items TO draqen_app;
