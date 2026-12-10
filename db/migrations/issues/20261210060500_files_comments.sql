-- +module: issues
-- +phase: expand
-- Owner: F04 (F04-U50, data-model 02 section 11 step 005). files (3.18), comments (3.15), attachments (3.19), reactions (3.16), mentions (3.17) and worklogs (3.21), with the rollup
-- triggers of issue_stats. The restrictive RLS guards of comments, attachments, worklogs, issue_events and issue_text_versions are in the rls file (step 010).
-- files carries importance, marked_by_id and marked_at (3.18, step 014) in the CREATE TABLE: step 014 of the data model adds them to a table that has not shipped, so the base file
-- creates the final shape and the 014 file holds the partial index, which migrationlint only allows CONCURRENTLY in a notx file. comments carries the F24 sent_translation_*
-- columns and the source value 'canned' (step 015, F-doc requests); the other 015 changes (indexes, the issues_touch redefinition, security.viewer_scope) are in the files that own them.
-- Foreign keys NOT created here (later modules add them NOT VALID, then VALIDATE): comments.email_message_id (email), import_job_id of comments, attachments and worklogs (import).
-- Surrogate key: mentions has the natural key (entity_type, entity_id, user_id) and no id; it gets id with a gen_random_uuid() default, never read.
-- Triggers: issues.trg_comments_guard (a reply is a child of a root comment of the same issue and takes its visibility; exposed_at is set when a comment becomes external; an external
-- comment that was exposed cannot become internal unless app.visibility_override is 'on', 3.15); issues.trg_attachments_guard (an attachment of a comment follows its visibility,
-- external to customer); issues.trg_worklogs_guard (started_on is at most one day away from started_at); issues.trg_stats_* keep comment_count, external_comment_count,
-- attachment_count, customer_attachment_count and time_spent_s of issue_stats (counts of rows that are not soft-deleted; rollup_* stay 0 at launch).
-- Grants (draqen_app only): all six tables are read and created; content is edited by column grants (storage_key, purpose and the uploader of a file never change, the author of a
-- comment never changes); rows of comments, attachments, reactions, mentions, worklogs and files are deleted by the purge and retention jobs.
-- +goose Up
CREATE TABLE files (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  storage_key text NOT NULL,
  filename text NOT NULL,
  mime_type text NOT NULL,
  size_bytes bigint NOT NULL,
  sha256 bytea,
  purpose text NOT NULL DEFAULT 'attachment',
  status text NOT NULL DEFAULT 'pending',
  scan_status text NOT NULL DEFAULT 'pending',
  scan_engine text,
  scanned_at timestamptz,
  width int,
  height int,
  extract_status text,
  extracted_text text,
  extracted_search tsvector,
  uploaded_by_type text NOT NULL,
  uploaded_by_id uuid,
  importance text NOT NULL DEFAULT 'normal',
  marked_by_id uuid,
  marked_at timestamptz,
  deleted_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (storage_key),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_files_marked_by_id FOREIGN KEY (workspace_id, marked_by_id) REFERENCES workspace_members (workspace_id, user_id),
  CHECK (char_length(filename) <= 255),
  CHECK (size_bytes BETWEEN 0 AND 104857600),
  CHECK (octet_length(sha256) = 32),
  CHECK (purpose IN ('attachment', 'editor_image', 'custom_field', 'email_inbound', 'branding', 'import', 'export', 'kb', 'avatar', 'share_snapshot', 'dashboard_report', 'project_resource')),
  CHECK (status IN ('pending', 'uploaded', 'deleted')),
  CHECK (scan_status IN ('pending', 'clean', 'infected', 'error', 'skipped')),
  CHECK (extract_status IS NULL OR extract_status IN ('pending', 'done', 'unsupported', 'error')),
  CHECK (octet_length(extracted_text) <= 1048576),
  CHECK (importance IN ('normal', 'not_important', 'keep')),
  CHECK ((importance = 'normal') = (marked_at IS NULL))
);
CREATE INDEX ix_files_created ON files (workspace_id, created_at DESC);
CREATE INDEX ix_files_pending ON files (status, created_at) WHERE status = 'pending';
CREATE INDEX ix_files_scan ON files (scan_status, created_at) WHERE scan_status IN ('pending', 'error');
CREATE INDEX ix_files_sha256 ON files (sha256);
CREATE INDEX ix_files_extracted_search ON files USING gin (extracted_search) WHERE extracted_search IS NOT NULL;

CREATE TABLE comments (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  parent_comment_id uuid,
  author_type text NOT NULL DEFAULT 'user',
  author_id uuid,
  visibility text NOT NULL,
  body_json jsonb NOT NULL,
  body_text text NOT NULL,
  source_lang text,
  source text NOT NULL DEFAULT 'web',
  email_message_id uuid,
  customer_seen_at timestamptz,
  anchor_field text,
  anchor_mark_id uuid,
  anchor_quote text,
  anchor_state text,
  exposed_at timestamptz,
  edited_at timestamptz,
  resolved_at timestamptz,
  resolved_by_id uuid,
  merged_from_issue_id uuid,
  sent_translation_lang text,
  sent_translation_json jsonb,
  sent_translation_provider text,
  origin text NOT NULL DEFAULT 'native',
  origin_source text,
  import_job_id uuid,
  search tsvector GENERATED ALWAYS AS (to_tsvector('simple', left(body_text, 200000))) STORED NOT NULL,
  version int NOT NULL DEFAULT 1,
  deleted_at timestamptz,
  deleted_by_type text,
  deleted_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_comments_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_comments_parent_comment_id FOREIGN KEY (workspace_id, parent_comment_id) REFERENCES comments (workspace_id, id),
  CONSTRAINT fk_comments_resolved_by_id FOREIGN KEY (workspace_id, resolved_by_id) REFERENCES workspace_members (workspace_id, user_id),
  CHECK (author_type IN ('user', 'customer', 'app', 'rule', 'loop', 'integration', 'sync', 'import', 'system')),
  CHECK (visibility IN ('internal', 'external')),
  CHECK (source IN ('web', 'email', 'api', 'slack', 'rule', 'teams', 'macro', 'canned', 'import', 'sync')),
  CHECK (char_length(source_lang) <= 10),
  CHECK (anchor_field IS NULL OR anchor_field IN ('description', 'acceptance_criteria', 'resolution_notes')),
  CHECK (anchor_state IS NULL OR anchor_state IN ('active', 'orphaned')),
  CHECK ((anchor_field IS NULL) = (anchor_mark_id IS NULL)),
  CHECK (char_length(anchor_quote) <= 500),
  CHECK (parent_comment_id IS NULL OR anchor_field IS NULL),
  CHECK (resolved_at IS NULL OR parent_comment_id IS NULL),
  CHECK ((sent_translation_lang IS NULL) = (sent_translation_json IS NULL)),
  CHECK ((sent_translation_provider IS NULL) = (sent_translation_lang IS NULL)),
  CHECK (char_length(sent_translation_lang) <= 10),
  CHECK (pg_column_size(sent_translation_json) < 262144),
  CHECK (origin IN ('native', 'imported', 'synced')),
  CHECK (origin = 'native' OR origin_source IS NOT NULL),
  CHECK (version >= 1)
);
CREATE INDEX ix_comments_issue ON comments (issue_id, created_at, id);
CREATE INDEX ix_comments_children ON comments (parent_comment_id, created_at, id) WHERE parent_comment_id IS NOT NULL;
CREATE INDEX ix_comments_author ON comments (workspace_id, author_id, created_at DESC) WHERE author_type = 'user';
CREATE INDEX ix_comments_search ON comments USING gin (search) WHERE deleted_at IS NULL;
CREATE INDEX ix_comments_email ON comments (email_message_id) WHERE email_message_id IS NOT NULL;
CREATE INDEX ix_comments_roots ON comments (issue_id, created_at, id) WHERE parent_comment_id IS NULL;
CREATE INDEX ix_comments_issue_vis ON comments (workspace_id, issue_id, visibility) WHERE deleted_at IS NULL;
CREATE INDEX ix_comments_anchor ON comments (issue_id, anchor_mark_id) WHERE anchor_mark_id IS NOT NULL;
CREATE INDEX ix_comments_import_job_id ON comments (workspace_id, import_job_id);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON comments FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE FUNCTION issues.trg_comments_guard() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_parent record;
BEGIN
  IF TG_OP = 'INSERT' AND NEW.parent_comment_id IS NOT NULL THEN
    SELECT p.parent_comment_id, p.issue_id, p.visibility INTO v_parent FROM public.comments p WHERE p.workspace_id = NEW.workspace_id AND p.id = NEW.parent_comment_id;
    IF NOT FOUND OR v_parent.parent_comment_id IS NOT NULL OR v_parent.issue_id <> NEW.issue_id THEN
      RAISE EXCEPTION 'the parent of a reply must be a root comment of the same issue' USING ERRCODE = '23514';
    END IF;
    NEW.visibility := v_parent.visibility;
  END IF;
  IF TG_OP = 'UPDATE' AND NEW.visibility IS DISTINCT FROM OLD.visibility THEN
    IF NEW.visibility = 'internal' AND OLD.exposed_at IS NOT NULL AND coalesce(current_setting('app.visibility_override', true), '') <> 'on' THEN
      RAISE EXCEPTION 'an exposed comment cannot become internal without the override' USING ERRCODE = '42501';
    END IF;
  END IF;
  IF NEW.visibility = 'external' AND NEW.exposed_at IS NULL THEN
    NEW.exposed_at := now();
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER comments_visibility_guard BEFORE INSERT OR UPDATE OF visibility, parent_comment_id ON comments FOR EACH ROW EXECUTE FUNCTION issues.trg_comments_guard();

CREATE TABLE attachments (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  comment_id uuid,
  kind text NOT NULL DEFAULT 'file',
  file_id uuid,
  url text,
  title text,
  visibility text NOT NULL DEFAULT 'internal',
  source text NOT NULL DEFAULT 'upload',
  created_by_type text NOT NULL DEFAULT 'user',
  created_by_id uuid,
  origin text NOT NULL DEFAULT 'native',
  origin_source text,
  import_job_id uuid,
  deleted_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_attachments_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_attachments_comment_id FOREIGN KEY (workspace_id, comment_id) REFERENCES comments (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_attachments_file_id FOREIGN KEY (workspace_id, file_id) REFERENCES files (workspace_id, id) ON DELETE RESTRICT,
  CHECK (kind IN ('file', 'link')),
  CHECK ((kind = 'file') = (file_id IS NOT NULL)),
  CHECK ((kind = 'link') = (url IS NOT NULL)),
  CHECK (url ~ '^https?://'),
  CHECK (visibility IN ('internal', 'customer')),
  CHECK (source IN ('upload', 'paste', 'email', 'import', 'unfurl')),
  CHECK (origin IN ('native', 'imported', 'synced'))
);
CREATE INDEX ix_attachments_issue ON attachments (issue_id, created_at) WHERE deleted_at IS NULL;
CREATE INDEX ix_attachments_comment ON attachments (comment_id) WHERE comment_id IS NOT NULL;
CREATE INDEX ix_attachments_file ON attachments (file_id) WHERE file_id IS NOT NULL;
CREATE INDEX ix_attachments_import_job_id ON attachments (workspace_id, import_job_id);

CREATE FUNCTION issues.trg_attachments_guard() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_comment_vis text;
BEGIN
  IF NEW.comment_id IS NOT NULL THEN
    SELECT c.visibility INTO v_comment_vis FROM public.comments c WHERE c.workspace_id = NEW.workspace_id AND c.id = NEW.comment_id;
    IF FOUND THEN
      NEW.visibility := CASE v_comment_vis WHEN 'external' THEN 'customer' ELSE 'internal' END;
    END IF;
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_attachments_guard BEFORE INSERT OR UPDATE OF comment_id, visibility ON attachments FOR EACH ROW EXECUTE FUNCTION issues.trg_attachments_guard();

CREATE TABLE reactions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  issue_id uuid,
  target_type text NOT NULL,
  target_id uuid NOT NULL,
  user_id uuid NOT NULL,
  emoji text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (target_type, target_id, user_id, emoji),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_reactions_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_reactions_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  CHECK (target_type IN ('issue', 'comment', 'document_comment', 'project_update')),
  CHECK ((issue_id IS NOT NULL) = (target_type IN ('issue', 'comment'))),
  CHECK (char_length(emoji) BETWEEN 1 AND 32)
);
CREATE INDEX ix_reactions_target ON reactions (target_type, target_id);
CREATE INDEX ix_reactions_issue ON reactions (issue_id) WHERE issue_id IS NOT NULL;
CREATE INDEX ix_reactions_user_id ON reactions (workspace_id, user_id);

CREATE TABLE mentions (
  workspace_id uuid NOT NULL,
  entity_type text NOT NULL,
  entity_id uuid NOT NULL,
  issue_id uuid,
  user_id uuid NOT NULL,
  visibility text NOT NULL,
  actor_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (entity_type, entity_id, user_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_mentions_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_mentions_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  CHECK (entity_type IN ('issue_description', 'issue_acceptance_criteria', 'issue_resolution_notes', 'comment', 'document', 'document_comment', 'project_update', 'kb_article')),
  CHECK ((issue_id IS NOT NULL) = (entity_type IN ('issue_description', 'issue_acceptance_criteria', 'issue_resolution_notes', 'comment'))),
  CHECK (visibility IN ('internal', 'external'))
);
CREATE INDEX ix_mentions_user_issue ON mentions (workspace_id, user_id, created_at DESC) WHERE issue_id IS NOT NULL;
CREATE INDEX ix_mentions_user ON mentions (workspace_id, user_id, created_at DESC);
CREATE INDEX ix_mentions_issue ON mentions (issue_id) WHERE issue_id IS NOT NULL;

CREATE TABLE worklogs (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  user_id uuid NOT NULL,
  started_at timestamptz NOT NULL DEFAULT now(),
  started_on date NOT NULL,
  is_billable boolean NOT NULL DEFAULT false,
  seconds int NOT NULL,
  description text,
  is_customer_visible boolean NOT NULL DEFAULT false,
  remaining_estimate_after_s int,
  origin text NOT NULL DEFAULT 'native',
  origin_source text,
  import_job_id uuid,
  version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_worklogs_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_worklogs_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  CHECK (seconds BETWEEN 1 AND 604800),
  CHECK (origin IN ('native', 'imported', 'synced')),
  CHECK (version >= 1)
);
CREATE INDEX ix_worklogs_issue ON worklogs (issue_id, started_at DESC, id DESC);
CREATE INDEX ix_worklogs_user ON worklogs (workspace_id, user_id, started_at DESC);
CREATE INDEX ix_worklogs_started_on ON worklogs (workspace_id, started_on);
CREATE INDEX ix_worklogs_billable ON worklogs (workspace_id, started_on) WHERE is_billable;
CREATE INDEX ix_worklogs_import_job_id ON worklogs (workspace_id, import_job_id);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON worklogs FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE FUNCTION issues.trg_worklogs_guard() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF abs(NEW.started_on - (NEW.started_at AT TIME ZONE 'UTC')::date) > 1 THEN
    RAISE EXCEPTION 'started_on is more than one day away from started_at' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_worklogs_guard BEFORE INSERT OR UPDATE OF started_at, started_on ON worklogs FOR EACH ROW EXECUTE FUNCTION issues.trg_worklogs_guard();

CREATE FUNCTION issues.stats_recount_comments(p_ws uuid, p_issue uuid) RETURNS void LANGUAGE sql SET search_path = pg_catalog, public AS $f$
  INSERT INTO public.issue_stats (workspace_id, issue_id, comment_count, external_comment_count)
  SELECT i.workspace_id, i.id, count(c.id), count(c.id) FILTER (WHERE c.visibility = 'external')
  FROM public.issues i LEFT JOIN public.comments c ON c.workspace_id = i.workspace_id AND c.issue_id = i.id AND c.deleted_at IS NULL
  WHERE i.workspace_id = p_ws AND i.id = p_issue GROUP BY i.workspace_id, i.id
  ON CONFLICT (issue_id) DO UPDATE SET comment_count = EXCLUDED.comment_count, external_comment_count = EXCLUDED.external_comment_count, updated_at = now()
$f$;
CREATE FUNCTION issues.stats_recount_attachments(p_ws uuid, p_issue uuid) RETURNS void LANGUAGE sql SET search_path = pg_catalog, public AS $f$
  INSERT INTO public.issue_stats (workspace_id, issue_id, attachment_count, customer_attachment_count)
  SELECT i.workspace_id, i.id, count(a.id), count(a.id) FILTER (WHERE a.visibility = 'customer')
  FROM public.issues i LEFT JOIN public.attachments a ON a.workspace_id = i.workspace_id AND a.issue_id = i.id AND a.deleted_at IS NULL
  WHERE i.workspace_id = p_ws AND i.id = p_issue GROUP BY i.workspace_id, i.id
  ON CONFLICT (issue_id) DO UPDATE SET attachment_count = EXCLUDED.attachment_count, customer_attachment_count = EXCLUDED.customer_attachment_count, updated_at = now()
$f$;
CREATE FUNCTION issues.stats_recount_time(p_ws uuid, p_issue uuid) RETURNS void LANGUAGE sql SET search_path = pg_catalog, public AS $f$
  INSERT INTO public.issue_stats (workspace_id, issue_id, time_spent_s)
  SELECT i.workspace_id, i.id, coalesce(sum(w.seconds), 0)
  FROM public.issues i LEFT JOIN public.worklogs w ON w.workspace_id = i.workspace_id AND w.issue_id = i.id
  WHERE i.workspace_id = p_ws AND i.id = p_issue GROUP BY i.workspace_id, i.id
  ON CONFLICT (issue_id) DO UPDATE SET time_spent_s = EXCLUDED.time_spent_s, updated_at = now()
$f$;
CREATE FUNCTION issues.trg_stats() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_fn text := TG_ARGV[0];
  v_old boolean := TG_OP = 'DELETE';
BEGIN
  IF TG_OP = 'UPDATE' THEN
    v_old := NEW.issue_id IS DISTINCT FROM OLD.issue_id;
  END IF;
  IF v_old THEN
    PERFORM CASE v_fn WHEN 'comments' THEN issues.stats_recount_comments(OLD.workspace_id, OLD.issue_id) WHEN 'attachments' THEN issues.stats_recount_attachments(OLD.workspace_id, OLD.issue_id)
      ELSE issues.stats_recount_time(OLD.workspace_id, OLD.issue_id) END;
  END IF;
  IF TG_OP <> 'DELETE' THEN
    PERFORM CASE v_fn WHEN 'comments' THEN issues.stats_recount_comments(NEW.workspace_id, NEW.issue_id) WHEN 'attachments' THEN issues.stats_recount_attachments(NEW.workspace_id, NEW.issue_id)
      ELSE issues.stats_recount_time(NEW.workspace_id, NEW.issue_id) END;
  END IF;
  RETURN NULL;
END
$f$;
CREATE TRIGGER trg_stats AFTER INSERT OR UPDATE OF issue_id, visibility, deleted_at OR DELETE ON comments FOR EACH ROW EXECUTE FUNCTION issues.trg_stats('comments');
CREATE TRIGGER trg_stats AFTER INSERT OR UPDATE OF issue_id, visibility, deleted_at OR DELETE ON attachments FOR EACH ROW EXECUTE FUNCTION issues.trg_stats('attachments');
CREATE TRIGGER trg_stats AFTER INSERT OR UPDATE OF issue_id, seconds OR DELETE ON worklogs FOR EACH ROW EXECUTE FUNCTION issues.trg_stats('worklogs');

REVOKE ALL ON FUNCTION issues.trg_comments_guard(), issues.trg_attachments_guard(), issues.trg_worklogs_guard(), issues.trg_stats() FROM PUBLIC;
REVOKE ALL ON FUNCTION issues.stats_recount_comments(uuid, uuid), issues.stats_recount_attachments(uuid, uuid), issues.stats_recount_time(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION issues.stats_recount_comments(uuid, uuid), issues.stats_recount_attachments(uuid, uuid), issues.stats_recount_time(uuid, uuid) TO draqen_app;
REVOKE ALL ON files, comments, attachments, reactions, mentions, worklogs FROM PUBLIC;
GRANT SELECT, INSERT, DELETE ON files, comments, attachments, reactions, mentions, worklogs TO draqen_app;
GRANT UPDATE (filename, mime_type, size_bytes, sha256, status, scan_status, scan_engine, scanned_at, width, height, extract_status, extracted_text, extracted_search, importance, marked_by_id, marked_at, deleted_at) ON files TO draqen_app;
GRANT UPDATE (issue_id, visibility, body_json, body_text, source_lang, email_message_id, customer_seen_at, anchor_state, exposed_at, edited_at, resolved_at, resolved_by_id, merged_from_issue_id,
  version, deleted_at, deleted_by_type, deleted_by_id, updated_at) ON comments TO draqen_app;
GRANT UPDATE (issue_id, visibility, title, deleted_at) ON attachments TO draqen_app;
GRANT UPDATE (issue_id, started_at, started_on, is_billable, seconds, description, is_customer_visible, remaining_estimate_after_s, version, updated_at) ON worklogs TO draqen_app;
