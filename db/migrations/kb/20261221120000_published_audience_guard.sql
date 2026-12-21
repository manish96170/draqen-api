-- +module: kb
-- +phase: expand
-- Owner: F13 module (kb), follow-up F13-published-audience-guard (F13 RULE-4 and RULE-6, data-model 04: the effective audience must not exceed the category audience). Database backstop of the
-- services: a published, live article is never wider than the effective audience of its category chain. The effective audience is the one of internal/kb/article and internal/kb/category: the chain
-- is read leaf to root (at most 4 levels), it is internal when any category of it is internal, archived or deleted, else customers when any is customers, else public; an article without a category
-- counts as internal. Allowed (article, category): public -> any; customers -> customers or internal; internal -> internal.
-- Refusal: SQLSTATE 23514 (check_violation) with the stable CONSTRAINT names ck_kb_articles_published_audience (article side) and ck_kb_categories_published_audience (category side); DETAIL is
-- 'article=<audience> category=<effective>' resp. 'count=<n>'. The services map both to 422 kb.audience_exceeds_category.
-- Article side: AFTER INSERT or UPDATE OF status, audience, category_id, deleted_at, only for a published row that is not deleted (so a restore of a published article is checked, and a draft, an archived or a
-- deleted article is unconstrained). Category side: AFTER UPDATE OF audience, parent_id: narrowing or reparenting a category is refused while a live published
-- article of its subtree would exceed the new chain. Archiving or deleting a category is not guarded here (the services refuse a delete with articles and have no archive writer); an archived or deleted
-- category still counts as internal when the chain of an article is read.
-- Locks and deadlocks: the services lock the category chain FOR SHARE (writers FOR UPDATE) root to leaf (depth, id) BEFORE the article row. The article trigger runs after its row is locked, so it takes the
-- same share locks (kb_lock_category_chain, root to leaf, then re-reads the chain in a fresh statement and repeats until the locked set covers it): under the service protocol the locks are already held and
-- nothing waits. A raw writer that took the article row first can wait on a category writer, but the category trigger takes NO article lock (it only reads), so no wait cycle exists: the category writer
-- never waits for an article row held by the waiting publisher. Either the publisher locks the chain first (the narrowing waits for its commit and then sees the published article) or the narrowing holds the
-- category first (the publisher waits and then reads the narrowed chain and is refused): exactly one consistent outcome.
-- SECURITY INVOKER: the app role reads both tables under RLS in the same workspace. Grants: EXECUTE on the four helper functions for draqen_app (the triggers call them as the invoker); none on the trigger functions.
-- +goose Up
CREATE FUNCTION kb_audience_allowed(p_article text, p_category text) RETURNS boolean LANGUAGE sql IMMUTABLE PARALLEL SAFE SET search_path = pg_catalog, public AS $f$
  SELECT CASE p_category
    WHEN 'public' THEN p_article IN ('public', 'customers', 'internal')
    WHEN 'customers' THEN p_article IN ('customers', 'internal')
    WHEN 'internal' THEN p_article = 'internal'
    ELSE false END
$f$;

CREATE FUNCTION kb_category_chain(p_ws uuid, p_cat uuid) RETURNS TABLE (id uuid, audience text, hidden boolean, depth smallint) LANGUAGE sql STABLE SET search_path = pg_catalog, public AS $f$
  WITH RECURSIVE up AS (
    SELECT k.id, k.parent_id, k.audience, (k.archived_at IS NOT NULL OR k.deleted_at IS NOT NULL) AS hidden, k.depth, 1 AS lvl
    FROM kb_categories k WHERE k.workspace_id = p_ws AND k.id = p_cat
    UNION ALL
    SELECT k.id, k.parent_id, k.audience, (k.archived_at IS NOT NULL OR k.deleted_at IS NOT NULL), k.depth, u.lvl + 1
    FROM kb_categories k JOIN up u ON k.workspace_id = p_ws AND k.id = u.parent_id WHERE u.lvl < 4)
  SELECT DISTINCT up.id, up.audience, up.hidden, up.depth FROM up
$f$;

CREATE FUNCTION kb_chain_audience(p_ws uuid, p_cat uuid) RETURNS text LANGUAGE sql STABLE SET search_path = pg_catalog, public AS $f$
  SELECT CASE WHEN count(*) = 0 OR bool_or(c.hidden OR c.audience = 'internal') THEN 'internal'
    WHEN bool_or(c.audience = 'customers') THEN 'customers' ELSE 'public' END
  FROM kb_category_chain(p_ws, p_cat) c
$f$;

CREATE FUNCTION kb_lock_category_chain(p_ws uuid, p_cat uuid) RETURNS void LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  locked uuid[];
  cur uuid[];
BEGIN
  FOR i IN 1..4 LOOP
    SELECT array_agg(x.id) INTO locked FROM (SELECT c.id FROM kb_categories c WHERE c.workspace_id = p_ws AND c.id IN (SELECT ch.id FROM kb_category_chain(p_ws, p_cat) ch)
      ORDER BY c.depth, c.id FOR SHARE OF c) x;
    SELECT array_agg(ch.id) INTO cur FROM kb_category_chain(p_ws, p_cat) ch;
    EXIT WHEN cur IS NULL OR cur <@ locked;
  END LOOP;
END
$f$;

CREATE FUNCTION kb_guard_published_article() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  eff text := 'internal';
BEGIN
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

CREATE FUNCTION kb_guard_category_audience() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  n bigint;
BEGIN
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

CREATE TRIGGER guard_published_audience AFTER INSERT OR UPDATE OF status, audience, category_id, deleted_at ON kb_articles
  FOR EACH ROW WHEN (NEW.status = 'published' AND NEW.deleted_at IS NULL) EXECUTE FUNCTION kb_guard_published_article();
CREATE TRIGGER guard_published_audience AFTER UPDATE OF audience, parent_id ON kb_categories
  FOR EACH ROW WHEN (OLD.audience IS DISTINCT FROM NEW.audience OR OLD.parent_id IS DISTINCT FROM NEW.parent_id) EXECUTE FUNCTION kb_guard_category_audience();

REVOKE ALL ON FUNCTION kb_audience_allowed(text, text), kb_category_chain(uuid, uuid), kb_chain_audience(uuid, uuid), kb_lock_category_chain(uuid, uuid),
  kb_guard_published_article(), kb_guard_category_audience() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION kb_audience_allowed(text, text), kb_category_chain(uuid, uuid), kb_chain_audience(uuid, uuid), kb_lock_category_chain(uuid, uuid) TO draqen_app;
