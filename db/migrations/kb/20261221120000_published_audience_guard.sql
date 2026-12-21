-- +module: kb
-- +phase: expand
-- Owner: F13 module (kb), follow-up F13-published-audience-guard (F13 RULE-4 and RULE-6, data-model 04: the effective audience must not exceed the category audience). Database backstop of the
-- services: a published, live article is never wider than the effective audience of its category chain. The effective audience is the one of internal/kb/article and internal/kb/category: the chain
-- is read leaf to root with no depth cutoff (cycle-safe: a recursive UNION stops on a repeated row; kb_categories has no acyclic trigger, the services refuse cycles), it is internal when any category of it is
-- internal, archived or deleted, else customers when any is customers, else public; an article without a category counts as internal. Allowed (article, category): public -> any; customers -> customers
-- or internal; internal -> internal.
-- Refusal: SQLSTATE 23514 (check_violation) with the stable CONSTRAINT names ck_kb_articles_published_audience (article side), ck_kb_categories_published_audience (category side),
-- ck_kb_categories_parent_language (a parent of another language) and ck_kb_workspace_immutable (workspace_id of a category or article changed; an AFTER trigger, so the row-level-security WITH CHECK refuses a tenant move of a tenant role first with 42501 and only a role that bypasses RLS reaches this refusal); DETAIL is 'article=<audience> category=<effective>'
-- resp. 'count=<n>'. The services map the first two to 422 kb.audience_exceeds_category.
-- Triggers (all AFTER ... FOR EACH ROW, SECURITY INVOKER, EXECUTE only through the trigger): articles: INSERT, and UPDATE OF status, audience, category_id, deleted_at when one of them changed, only for a
-- published row that is not deleted (a restore of a published article is checked; drafts, archived and deleted rows and every body, title or autosave edit are unconstrained and take no lock). Categories:
-- UPDATE OF audience, parent_id, archived_at, deleted_at when one changed (narrowing, reparenting, archiving, deleting), and the language rule on INSERT and UPDATE OF parent_id, language (it takes the guard lock too, so a language change and a child insert never both commit).
-- LOCK PROTOCOL, one rule for every writer of a RULE-4 relevant change: take the workspace guard lock FIRST, then anything else.
--   1. transaction advisory lock hashtextextended('kbguard:' || workspace_id, 0): one per workspace, shared by category and article writers (the services take it through kb.LockGuard before their
--      kbcat:<workspace>:<language> lock and before any row lock, only in the paths that can change a guarded value: category audience, move and delete; article update that sets category or audience).
--   2. the existing locks of the services (language advisory lock, category rows root to leaf, article row), unchanged.
--   The trigger NEVER waits: it calls pg_try_advisory_xact_lock on the same key (re-entrant, so a conforming transaction succeeds) and raises 40001 when another transaction holds it; a raw writer
--   (no service) that gets the lock keeps it to commit. It then validates by READ only (READ COMMITTED sees every committed change; the holder excludes every uncommitted one). So two guarded writers never
--   overlap: one commits first, the other either waits at step 1 (service) or gets 40001 and is retried as a whole (raw), and then sees the committed result and is refused (23514) or passes.
--   No wait cycle: the only blocking acquisition is step 1, taken before any other lock; nothing waits for step 1 while holding a row lock of this protocol except a raw writer, which uses try and fails.
-- Trigger order: PostgreSQL fires triggers of the same kind and event in alphabetical order of their names, so aa_guard_workspace_immutable runs BEFORE every other guard trigger of a table: a workspace move
-- is refused permanently (23514) before a guard can answer 40001 (retry) or another 23514 for the same statement.
-- Isolation: both guards raise 40001 outside READ COMMITTED (a snapshot cannot see the change it excluded). search_path ends with pg_temp: a temp table cannot shadow kb_articles or kb_categories.
-- Existing data: the migration scans and repairs nothing; the triggers fire on new writes only, so a database that already holds a published article wider than its category migrates cleanly and keeps it
-- until that row or its category is written again (then the write is refused). Workspace-wide serialisation of category audience/move/delete and of publish or audience/category changes is the cost
-- (OWNER-visible); autosave and content edits are unaffected.
-- SECURITY INVOKER: the app role reads both tables under RLS in its workspace (the guard reads the writer's own workspace rows; a chain it cannot see counts as internal, so the article side fails closed).
-- Grants: EXECUTE on the helper functions (and kb_guard_enter) for draqen_app (the triggers call them as the invoker); none on the trigger functions.
-- +goose Up
CREATE FUNCTION kb_audience_allowed(p_article text, p_category text) RETURNS boolean LANGUAGE sql IMMUTABLE PARALLEL SAFE SET search_path = pg_catalog, public, pg_temp AS $f$
  SELECT CASE p_category
    WHEN 'public' THEN p_article IN ('public', 'customers', 'internal')
    WHEN 'customers' THEN p_article IN ('customers', 'internal')
    WHEN 'internal' THEN p_article = 'internal'
    ELSE false END
$f$;

CREATE FUNCTION kb_category_chain(p_ws uuid, p_cat uuid) RETURNS TABLE (id uuid, audience text, hidden boolean) LANGUAGE sql STABLE SET search_path = pg_catalog, public, pg_temp AS $f$
  WITH RECURSIVE up AS (
    SELECT k.id, k.parent_id, k.audience, (k.archived_at IS NOT NULL OR k.deleted_at IS NOT NULL) AS hidden FROM public.kb_categories k WHERE k.workspace_id = p_ws AND k.id = p_cat
    UNION
    SELECT k.id, k.parent_id, k.audience, (k.archived_at IS NOT NULL OR k.deleted_at IS NOT NULL) FROM public.kb_categories k JOIN up u ON k.workspace_id = p_ws AND k.id = u.parent_id)
  SELECT up.id, up.audience, up.hidden FROM up
$f$;

CREATE FUNCTION kb_chain_audience(p_ws uuid, p_cat uuid) RETURNS text LANGUAGE sql STABLE SET search_path = pg_catalog, public, pg_temp AS $f$
  SELECT CASE WHEN count(*) = 0 OR bool_or(c.hidden OR c.audience = 'internal') THEN 'internal'
    WHEN bool_or(c.audience = 'customers') THEN 'customers' ELSE 'public' END
  FROM kb_category_chain(p_ws, p_cat) c
$f$;

CREATE FUNCTION kb_guard_enter(p_ws uuid) RETURNS void LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $f$
BEGIN
  IF current_setting('transaction_isolation') <> 'read committed' THEN
    RAISE EXCEPTION 'kb audience guard needs READ COMMITTED: a snapshot cannot see the change the guard lock excludes' USING ERRCODE = '40001';
  END IF;
  IF NOT pg_try_advisory_xact_lock(hashtextextended('kbguard:' || p_ws::text, 0)) THEN
    RAISE EXCEPTION 'kb audience guard is held by another transaction: retry the whole transaction' USING ERRCODE = '40001';
  END IF;
END
$f$;

CREATE FUNCTION kb_guard_published_article() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $f$
DECLARE
  eff text := 'internal';
BEGIN
  PERFORM kb_guard_enter(NEW.workspace_id);
  IF NEW.category_id IS NOT NULL THEN
    eff := kb_chain_audience(NEW.workspace_id, NEW.category_id);
  END IF;
  IF NOT kb_audience_allowed(NEW.audience, eff) THEN
    RAISE EXCEPTION 'ck_kb_articles_published_audience: a published article of audience % cannot sit in a % category', NEW.audience, eff
      USING ERRCODE = '23514', CONSTRAINT = 'ck_kb_articles_published_audience', DETAIL = 'article=' || NEW.audience || ' category=' || eff;
  END IF;
  RETURN NULL;
END
$f$;

CREATE FUNCTION kb_guard_category_audience() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $f$
DECLARE
  n bigint;
BEGIN
  PERFORM kb_guard_enter(NEW.workspace_id);
  SELECT count(*) INTO n FROM kb_articles a
  WHERE a.workspace_id = NEW.workspace_id AND a.status = 'published' AND a.deleted_at IS NULL AND a.audience <> 'internal'
    AND a.category_id IN (WITH RECURSIVE down AS (
        SELECT NEW.id AS id
        UNION
        SELECT k.id FROM kb_categories k JOIN down d ON k.workspace_id = NEW.workspace_id AND k.parent_id = d.id)
      SELECT down.id FROM down)
    AND NOT kb_audience_allowed(a.audience, kb_chain_audience(NEW.workspace_id, a.category_id));
  IF n > 0 THEN
    RAISE EXCEPTION 'ck_kb_categories_published_audience: % published articles are wider than this category chain', n
      USING ERRCODE = '23514', CONSTRAINT = 'ck_kb_categories_published_audience', DETAIL = 'count=' || n;
  END IF;
  RETURN NULL;
END
$f$;

CREATE FUNCTION kb_guard_category_language() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $f$
BEGIN
  PERFORM kb_guard_enter(NEW.workspace_id);
  IF EXISTS (SELECT 1 FROM kb_categories k WHERE k.workspace_id = NEW.workspace_id AND ((k.id = NEW.parent_id AND k.language <> NEW.language) OR (k.parent_id = NEW.id AND k.language <> NEW.language))) THEN
    RAISE EXCEPTION 'ck_kb_categories_parent_language: a category and its parent use the same language' USING ERRCODE = '23514', CONSTRAINT = 'ck_kb_categories_parent_language';
  END IF;
  RETURN NULL;
END
$f$;

CREATE TRIGGER guard_parent_language_ins AFTER INSERT ON kb_categories FOR EACH ROW WHEN (NEW.parent_id IS NOT NULL) EXECUTE FUNCTION kb_guard_category_language();
CREATE TRIGGER guard_parent_language_upd AFTER UPDATE OF parent_id, language ON kb_categories
  FOR EACH ROW WHEN (OLD.parent_id IS DISTINCT FROM NEW.parent_id OR OLD.language IS DISTINCT FROM NEW.language) EXECUTE FUNCTION kb_guard_category_language();

CREATE TRIGGER guard_published_audience_ins AFTER INSERT ON kb_articles
  FOR EACH ROW WHEN (NEW.status = 'published' AND NEW.deleted_at IS NULL) EXECUTE FUNCTION kb_guard_published_article();
CREATE TRIGGER guard_published_audience_upd AFTER UPDATE OF status, audience, category_id, deleted_at ON kb_articles
  FOR EACH ROW WHEN (NEW.status = 'published' AND NEW.deleted_at IS NULL AND (OLD.status IS DISTINCT FROM NEW.status OR OLD.audience IS DISTINCT FROM NEW.audience
    OR OLD.category_id IS DISTINCT FROM NEW.category_id OR OLD.deleted_at IS DISTINCT FROM NEW.deleted_at)) EXECUTE FUNCTION kb_guard_published_article();
CREATE TRIGGER guard_published_audience AFTER UPDATE OF audience, parent_id, archived_at, deleted_at ON kb_categories
  FOR EACH ROW WHEN (OLD.audience IS DISTINCT FROM NEW.audience OR OLD.parent_id IS DISTINCT FROM NEW.parent_id OR OLD.archived_at IS DISTINCT FROM NEW.archived_at
    OR OLD.deleted_at IS DISTINCT FROM NEW.deleted_at) EXECUTE FUNCTION kb_guard_category_audience();

CREATE FUNCTION kb_guard_workspace_immutable() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $f$
BEGIN
  RAISE EXCEPTION 'ck_kb_workspace_immutable: the workspace of a % row never changes', TG_TABLE_NAME USING ERRCODE = '23514', CONSTRAINT = 'ck_kb_workspace_immutable';
END
$f$;
CREATE TRIGGER aa_guard_workspace_immutable AFTER UPDATE OF workspace_id ON kb_categories FOR EACH ROW WHEN (OLD.workspace_id IS DISTINCT FROM NEW.workspace_id) EXECUTE FUNCTION kb_guard_workspace_immutable();
CREATE TRIGGER aa_guard_workspace_immutable AFTER UPDATE OF workspace_id ON kb_articles FOR EACH ROW WHEN (OLD.workspace_id IS DISTINCT FROM NEW.workspace_id) EXECUTE FUNCTION kb_guard_workspace_immutable();

REVOKE ALL ON FUNCTION kb_audience_allowed(text, text), kb_category_chain(uuid, uuid), kb_chain_audience(uuid, uuid), kb_guard_enter(uuid),
  kb_guard_published_article(), kb_guard_category_audience(), kb_guard_category_language(), kb_guard_workspace_immutable() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION kb_audience_allowed(text, text), kb_category_chain(uuid, uuid), kb_chain_audience(uuid, uuid), kb_guard_enter(uuid) TO draqen_app;
