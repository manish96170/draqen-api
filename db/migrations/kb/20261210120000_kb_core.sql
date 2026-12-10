-- +module: kb
-- +phase: expand
-- Owner: F13 module (kb), written by F10 (F10-92, data-model 04 section 19 step 16). kb_sites (14.2, one per workspace), kb_translation_groups (14.4), kb_categories (14.3), kb_articles (14.5),
-- kb_article_versions (14.6) and kb_audience_scopes (14.7), with the language-aware full text search (kb_articles.search is generated from the regconfig column search_config, so the
-- expression is immutable) and its indexes. kb_slug_redirects and kb_event_buffer (F13 R-3, R-4) are tables of KB-01 and are not created here.
-- kb_articles and kb_article_versions point at each other: kb_articles is created first, kb_article_versions second, then kb_articles.published_version_id and draft_version_id are added as
-- DEFERRABLE INITIALLY DEFERRED constraints (NOT VALID, then VALIDATE). The self foreign key kb_article_versions.source_version_id is the F13 R-1 pointer (the data-model list also names a foreign key
-- from it to versions; that is an extraction artefact of the same column name and is not created, see the PR).
-- Deferred or absent: kb_audience_scopes.scope_id is polymorphic (customers or customer_tiers, enforced by trigger once the customers module exists); the tier reference waits for F14-44.
-- Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE on every table of the module. RLS: ENABLE, FORCE and ws_isolation on the six tables. The public read path is the next file.
-- +goose Up
CREATE TABLE kb_sites (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1,
  is_public_enabled boolean NOT NULL DEFAULT false,
  public_slug text NOT NULL CHECK (public_slug ~ '^[a-z0-9-]{3,40}$'),
  custom_domain text CHECK (custom_domain = lower(custom_domain)),
  domain_verified_at timestamptz,
  domain_txt_token text,
  domain_check_at timestamptz,
  domain_status text NOT NULL DEFAULT 'none' CHECK (domain_status IN ('none', 'pending', 'verified', 'failed')),
  renderer_state jsonb NOT NULL DEFAULT '{}',
  default_language text NOT NULL DEFAULT 'en',
  enabled_languages text[] NOT NULL DEFAULT '{en}',
  seo jsonb NOT NULL DEFAULT '{}',
  content_version bigint NOT NULL DEFAULT 0,
  layout jsonb NOT NULL DEFAULT '{}',
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  UNIQUE (workspace_id),
  UNIQUE (public_slug),
  CHECK ((domain_status = 'verified') = (domain_verified_at IS NOT NULL))
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON kb_sites FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_kb_sites_domain ON kb_sites (lower(custom_domain)) WHERE custom_domain IS NOT NULL;

CREATE TABLE kb_translation_groups (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  default_language text NOT NULL,
  kind text NOT NULL CHECK (kind IN ('article', 'category')),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON kb_translation_groups FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_kb_translation_groups_kind ON kb_translation_groups (workspace_id, kind);

CREATE TABLE kb_categories (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  archived_at timestamptz,
  deleted_at timestamptz,
  version int NOT NULL DEFAULT 1,
  parent_id uuid,
  slug text NOT NULL,
  language text NOT NULL,
  translation_group_id uuid,
  name text NOT NULL,
  description text,
  icon text,
  audience text NOT NULL DEFAULT 'public' CHECK (audience IN ('public', 'customers', 'internal')),
  sort_key text COLLATE "C" NOT NULL,
  article_count int NOT NULL DEFAULT 0,
  path text NOT NULL,
  depth smallint NOT NULL DEFAULT 1 CHECK (depth BETWEEN 1 AND 3),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_kb_categories_translation_group_id FOREIGN KEY (workspace_id, translation_group_id) REFERENCES kb_translation_groups (workspace_id, id),
  CONSTRAINT fk_kb_categories_parent_id FOREIGN KEY (workspace_id, parent_id) REFERENCES kb_categories (workspace_id, id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON kb_categories FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_kb_categories_slug ON kb_categories (workspace_id, language, coalesce(parent_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(slug)) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX ux_kb_categories_translation ON kb_categories (translation_group_id, language) WHERE translation_group_id IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX ix_kb_categories_tree ON kb_categories (workspace_id, language, audience, parent_id, sort_key, id) WHERE deleted_at IS NULL;
CREATE INDEX ix_kb_categories_parent_id ON kb_categories (workspace_id, parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX ix_kb_categories_translation_group_id ON kb_categories (workspace_id, translation_group_id) WHERE translation_group_id IS NOT NULL;

CREATE TABLE kb_articles (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  archived_at timestamptz,
  deleted_at timestamptz,
  version int NOT NULL DEFAULT 1,
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  category_id uuid,
  translation_group_id uuid NOT NULL,
  language text NOT NULL,
  slug text NOT NULL,
  audience text NOT NULL DEFAULT 'internal' CHECK (audience IN ('public', 'customers', 'internal')),
  status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'in_review', 'published', 'archived')),
  title text NOT NULL DEFAULT '',
  summary text CHECK (char_length(summary) <= 300),
  body_json jsonb,
  body_text text,
  tags text[] NOT NULL DEFAULT '{}',
  search_config regconfig NOT NULL DEFAULT 'simple',
  search tsvector GENERATED ALWAYS AS (setweight(to_tsvector(search_config, coalesce(title, '')), 'A') || setweight(to_tsvector(search_config, coalesce(summary, '')), 'B') || setweight(to_tsvector(search_config, coalesce(body_text, '')), 'C')) STORED,
  published_version_id uuid,
  draft_version_id uuid,
  published_at timestamptz,
  scheduled_publish_at timestamptz,
  owner_id uuid,
  review_due_at timestamptz,
  is_machine_translated_draft boolean NOT NULL DEFAULT false,
  source_article_id uuid,
  view_count bigint NOT NULL DEFAULT 0,
  helpful_yes int NOT NULL DEFAULT 0,
  helpful_no int NOT NULL DEFAULT 0,
  etag text NOT NULL,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (status <> 'published' OR published_version_id IS NOT NULL),
  CHECK (audience <> 'public' OR category_id IS NOT NULL),
  CONSTRAINT fk_kb_articles_category_id FOREIGN KEY (workspace_id, category_id) REFERENCES kb_categories (workspace_id, id),
  CONSTRAINT fk_kb_articles_translation_group_id FOREIGN KEY (workspace_id, translation_group_id) REFERENCES kb_translation_groups (workspace_id, id),
  CONSTRAINT fk_kb_articles_owner_id FOREIGN KEY (workspace_id, owner_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON kb_articles FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_kb_articles_slug ON kb_articles (workspace_id, language, lower(slug)) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX ux_kb_articles_translation ON kb_articles (translation_group_id, language) WHERE deleted_at IS NULL;
CREATE INDEX ix_kb_articles_lists ON kb_articles (workspace_id, language, audience, category_id, published_at DESC, id DESC) WHERE status = 'published' AND deleted_at IS NULL;
CREATE INDEX ix_kb_articles_queue ON kb_articles (workspace_id, status, updated_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX ix_kb_articles_review_owner ON kb_articles (workspace_id, owner_id, review_due_at) WHERE status = 'published';
CREATE INDEX ix_kb_articles_review_due ON kb_articles (workspace_id, review_due_at) WHERE status = 'published';
CREATE INDEX ix_kb_articles_scheduled ON kb_articles (scheduled_publish_at) WHERE scheduled_publish_at IS NOT NULL AND status <> 'published' AND deleted_at IS NULL;
CREATE INDEX ix_kb_articles_search ON kb_articles USING gin (search);
CREATE INDEX ix_kb_articles_tags ON kb_articles USING gin (tags);
CREATE INDEX ix_kb_articles_title_trgm ON kb_articles USING gin (title gin_trgm_ops);
CREATE INDEX ix_kb_articles_category_id ON kb_articles (workspace_id, category_id) WHERE category_id IS NOT NULL;
CREATE INDEX ix_kb_articles_owner_id ON kb_articles (workspace_id, owner_id) WHERE owner_id IS NOT NULL;

CREATE TABLE kb_article_versions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  article_id uuid NOT NULL,
  version_no int NOT NULL,
  state text NOT NULL CHECK (state IN ('draft', 'in_review', 'published', 'superseded')),
  title text NOT NULL,
  summary text,
  body_json jsonb NOT NULL,
  body_text text NOT NULL,
  category_id uuid,
  audience text NOT NULL CHECK (audience IN ('public', 'customers', 'internal')),
  author_id uuid,
  reviewer_id uuid,
  review_state text CHECK (review_state IN ('requested', 'approved', 'changes_requested')),
  review_comment text,
  change_note text,
  machine_translated boolean NOT NULL DEFAULT false,
  source_version_id uuid,
  review_hash text,
  reviewed_human boolean NOT NULL DEFAULT false,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  UNIQUE (article_id, version_no),
  CONSTRAINT fk_kb_article_versions_article_id FOREIGN KEY (workspace_id, article_id) REFERENCES kb_articles (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_kb_article_versions_category_id FOREIGN KEY (workspace_id, category_id) REFERENCES kb_categories (workspace_id, id),
  CONSTRAINT fk_kb_article_versions_author_id FOREIGN KEY (workspace_id, author_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_kb_article_versions_reviewer_id FOREIGN KEY (workspace_id, reviewer_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_kb_article_versions_source_version_id FOREIGN KEY (workspace_id, source_version_id) REFERENCES kb_article_versions (workspace_id, id)
);

CREATE INDEX ix_kb_article_versions_history ON kb_article_versions (workspace_id, article_id, version_no DESC);
CREATE INDEX ix_kb_article_versions_author_id ON kb_article_versions (workspace_id, author_id) WHERE author_id IS NOT NULL;
CREATE INDEX ix_kb_article_versions_category_id ON kb_article_versions (workspace_id, category_id) WHERE category_id IS NOT NULL;
CREATE INDEX ix_kb_article_versions_reviewer_id ON kb_article_versions (workspace_id, reviewer_id) WHERE reviewer_id IS NOT NULL;
CREATE INDEX ix_kb_article_versions_source_version_id ON kb_article_versions (workspace_id, source_version_id) WHERE source_version_id IS NOT NULL;
ALTER TABLE kb_articles ADD CONSTRAINT fk_kb_articles_published_version_id FOREIGN KEY (workspace_id, published_version_id) REFERENCES kb_article_versions (workspace_id, id) DEFERRABLE INITIALLY DEFERRED NOT VALID;
ALTER TABLE kb_articles VALIDATE CONSTRAINT fk_kb_articles_published_version_id;
ALTER TABLE kb_articles ADD CONSTRAINT fk_kb_articles_draft_version_id FOREIGN KEY (workspace_id, draft_version_id) REFERENCES kb_article_versions (workspace_id, id) DEFERRABLE INITIALLY DEFERRED NOT VALID;
ALTER TABLE kb_articles VALIDATE CONSTRAINT fk_kb_articles_draft_version_id;
CREATE INDEX ix_kb_articles_published_version_id ON kb_articles (workspace_id, published_version_id) WHERE published_version_id IS NOT NULL;
CREATE INDEX ix_kb_articles_draft_version_id ON kb_articles (workspace_id, draft_version_id) WHERE draft_version_id IS NOT NULL;

CREATE TABLE kb_audience_scopes (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  target_type text NOT NULL CHECK (target_type IN ('article', 'category')),
  target_id uuid NOT NULL,
  scope_type text NOT NULL CHECK (scope_type IN ('customer', 'tier')),
  scope_id uuid NOT NULL,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  UNIQUE (target_type, target_id, scope_type, scope_id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON kb_audience_scopes FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_kb_audience_scopes_target ON kb_audience_scopes (workspace_id, target_type, target_id);
CREATE INDEX ix_kb_audience_scopes_scope ON kb_audience_scopes (workspace_id, scope_type, scope_id);

ALTER TABLE kb_sites ENABLE ROW LEVEL SECURITY;
ALTER TABLE kb_sites FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON kb_sites USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE kb_translation_groups ENABLE ROW LEVEL SECURITY;
ALTER TABLE kb_translation_groups FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON kb_translation_groups USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE kb_categories ENABLE ROW LEVEL SECURITY;
ALTER TABLE kb_categories FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON kb_categories USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE kb_articles ENABLE ROW LEVEL SECURITY;
ALTER TABLE kb_articles FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON kb_articles USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE kb_article_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE kb_article_versions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON kb_article_versions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE kb_audience_scopes ENABLE ROW LEVEL SECURITY;
ALTER TABLE kb_audience_scopes FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON kb_audience_scopes USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

REVOKE ALL ON kb_sites, kb_translation_groups, kb_categories, kb_articles, kb_article_versions, kb_audience_scopes FROM PUBLIC;

GRANT SELECT, INSERT, UPDATE, DELETE ON kb_sites, kb_translation_groups, kb_categories, kb_articles, kb_article_versions, kb_audience_scopes TO draqen_app;
