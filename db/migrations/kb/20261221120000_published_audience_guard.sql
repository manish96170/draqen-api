-- +module: kb
-- +phase: expand
-- Owner: F13 module (kb), follow-up F13-published-audience-guard (F13 RULE-4 and RULE-6, data-model 04: the effective audience must not exceed the category audience). Database backstop of the
-- services: a published, live article is never wider than the effective audience of its category chain. The effective audience is the one of internal/kb/article and internal/kb/category: the chain
-- is read leaf to root (at most 4 levels), it is internal when any category of it is internal, archived or deleted, else customers when any is customers, else public; an article without a category
-- counts as internal. Allowed (article, category): public -> any; customers -> customers or internal; internal -> internal.
-- Refusal: SQLSTATE 23514 (check_violation) with the stable CONSTRAINT names ck_kb_articles_published_audience (article side) and ck_kb_categories_published_audience (category side); DETAIL is
-- 'article=<audience> category=<effective>' resp. 'count=<n>'. The services map both to 422 kb.audience_exceeds_category.
-- Article side: AFTER INSERT, and AFTER UPDATE OF status, audience, category_id, deleted_at when one of those values changed, only for a published row that is not deleted (so a restore of a published article is
-- checked, a draft, an archived or a deleted article is unconstrained, and an unrelated edit never reads the chain). Category side: AFTER UPDATE OF audience, parent_id, archived_at, deleted_at when one changed:
-- narrowing, reparenting, archiving or deleting a category is refused while a live published article of its subtree would exceed the new chain (an archived or deleted category counts as internal).
-- LOCK PROTOCOL (every writer, in this order; a later step never precedes an earlier one):
--   1. advisory xact lock kbcat:<workspace>:<language> (key of the category service, RULE-16). Taken by the category service first, and by the category guard trigger (re-entrant). One language per chain.
--   2. category rows: services lock the affected set FOR UPDATE root to leaf (depth, id) in one statement; an article writer locks its chain FOR SHARE root to leaf in one statement (the article trigger
--      repeats it, a no-op under the service protocol) and resolves the chain again: a changed chain raises 40001, never a second locking pass.
--   3. the article row (the article trigger runs after it is locked; it takes only step 2 locks, which an article writer already holds).
--   The category guard trigger takes step 1 only and READS articles without locks, so no wait cycle: category writers wait on 1, then 2; article writers wait on 2 only.
-- Outcome of a race: whoever locks the category rows first wins; the other then sees the committed result and is refused (23514). Outside READ COMMITTED both guards raise 40001 (a snapshot cannot see the
-- change it waited for). Languages: a category trigger (ck_kb_categories_parent_language, 23514) refuses a parent of another language, on INSERT and on UPDATE of parent_id or language, so every chain is
-- single-language and one advisory lock covers it; the services already enforce this (OWNER-visible backstop). search_path ends with pg_temp: a temp table cannot shadow kb_articles or kb_categories.
-- SECURITY INVOKER: the app role reads both tables under RLS in the same workspace. Grants: EXECUTE on the four helper functions for draqen_app (the triggers call them as the invoker); none on the trigger functions.
-- +goose Up
CREATE FUNCTION kb_audience_allowed(p_article text, p_category text) RETURNS boolean LANGUAGE sql IMMUTABLE PARALLEL SAFE SET search_path = pg_catalog, public, pg_temp AS $f$
  SELECT CASE p_category
    WHEN 'public' THEN p_article IN ('public', 'customers', 'internal')
    WHEN 'customers' THEN p_article IN ('customers', 'internal')
    WHEN 'internal' THEN p_article = 'internal'
    ELSE false END
$f$;

CREATE FUNCTION kb_category_chain(p_ws uuid, p_cat uuid) RETURNS TABLE (id uuid, audience text, hidden boolean, depth smallint) LANGUAGE sql STABLE SET search_path = pg_catalog, public, pg_temp AS $f$
  WITH RECURSIVE up AS (
    SELECT k.id, k.parent_id, k.audience, (k.archived_at IS NOT NULL OR k.deleted_at IS NOT NULL) AS hidden, k.depth, 1 AS lvl
    FROM kb_categories k WHERE k.workspace_id = p_ws AND k.id = p_cat
    UNION ALL
    SELECT k.id, k.parent_id, k.audience, (k.archived_at IS NOT NULL OR k.deleted_at IS NOT NULL), k.depth, u.lvl + 1
    FROM kb_categories k JOIN up u ON k.workspace_id = p_ws AND k.id = u.parent_id WHERE u.lvl < 4)
  SELECT DISTINCT up.id, up.audience, up.hidden, up.depth FROM up
$f$;

CREATE FUNCTION kb_chain_audience(p_ws uuid, p_cat uuid) RETURNS text LANGUAGE sql STABLE SET search_path = pg_catalog, public, pg_temp AS $f$
  SELECT CASE WHEN count(*) = 0 OR bool_or(c.hidden OR c.audience = 'internal') THEN 'internal'
    WHEN bool_or(c.audience = 'customers') THEN 'customers' ELSE 'public' END
  FROM kb_category_chain(p_ws, p_cat) c
$f$;

CREATE FUNCTION kb_lock_category_chain(p_ws uuid, p_cat uuid) RETURNS void LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $f$
DECLARE
  before_ids uuid[];
  after_ids uuid[];
BEGIN
  SELECT array_agg(ch.id ORDER BY ch.id) INTO before_ids FROM kb_category_chain(p_ws, p_cat) ch;
  IF before_ids IS NULL THEN
    RETURN;
  END IF;
  PERFORM c.id FROM kb_categories c WHERE c.workspace_id = p_ws AND c.id = ANY(before_ids) ORDER BY c.depth, c.id FOR SHARE OF c;
  SELECT array_agg(ch.id ORDER BY ch.id) INTO after_ids FROM kb_category_chain(p_ws, p_cat) ch;
  IF before_ids IS DISTINCT FROM after_ids THEN
    RAISE EXCEPTION 'kb category chain changed while it was locked' USING ERRCODE = '40001';
  END IF;
END
$f$;

CREATE FUNCTION kb_guard_published_article() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $f$
DECLARE
  eff text := 'internal';
BEGIN
  IF current_setting('transaction_isolation') <> 'read committed' THEN
    RAISE EXCEPTION 'kb audience guard needs READ COMMITTED: a snapshot cannot see the concurrent change it waits for' USING ERRCODE = '40001';
  END IF;
  IF NEW.category_id IS NOT NULL THEN
    PERFORM kb_lock_category_chain(NEW.workspace_id, NEW.category_id);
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
  IF current_setting('transaction_isolation') <> 'read committed' THEN
    RAISE EXCEPTION 'kb audience guard needs READ COMMITTED: a snapshot cannot see the concurrent change it waits for' USING ERRCODE = '40001';
  END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended('kbcat:' || NEW.workspace_id::text || ':' || NEW.language, 0));
  SELECT count(*) INTO n FROM kb_articles a
  WHERE a.workspace_id = NEW.workspace_id AND a.status = 'published' AND a.deleted_at IS NULL AND a.audience <> 'internal'
    AND a.category_id IN (WITH RECURSIVE down AS (
        SELECT NEW.id AS id, 1 AS lvl
        UNION ALL
        SELECT k.id, d.lvl + 1 FROM kb_categories k JOIN down d ON k.workspace_id = NEW.workspace_id AND k.parent_id = d.id WHERE d.lvl < 4)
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

REVOKE ALL ON FUNCTION kb_audience_allowed(text, text), kb_category_chain(uuid, uuid), kb_chain_audience(uuid, uuid), kb_lock_category_chain(uuid, uuid),
  kb_guard_published_article(), kb_guard_category_audience(), kb_guard_category_language() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION kb_audience_allowed(text, text), kb_category_chain(uuid, uuid), kb_chain_audience(uuid, uuid), kb_lock_category_chain(uuid, uuid) TO draqen_app;
