-- +module: kb
-- +phase: expand
-- Owner: F13 module (kb), unit F13-KB-09 (RULE-3, audience scopes). Database backstop of the scope services: a kb_audience_scopes row names a target (article or category) and a scope (customer or tier) of ITS OWN workspace.
-- kb_audience_scopes has no foreign key on target_id or scope_id (both are polymorphic by type), so a raw writer or a service bug could store an id of another tenant or an id that does not exist.
-- Trigger guard_scope_refs: BEFORE INSERT OR UPDATE OF target_type, target_id, scope_type, scope_id, FOR EACH ROW. It checks that the target is a kb_articles (target_type article) or kb_categories (category) row and the scope a customers
-- (scope_type customer) or customer_tiers (tier) row, each with the same workspace_id as the scope row. Refusal: SQLSTATE 23514 (check_violation) with CONSTRAINT ck_kb_audience_scopes_ref and DETAIL 'target' or 'scope' (never an id).
-- AFTER trigger, like ck_kb_workspace_immutable: the row-level-security WITH CHECK refuses a tenant move of a tenant role first (42501); a role that bypasses RLS reaches the trigger, which checks the row against its NEW workspace (stale ids fail 23514). SECURITY INVOKER: the lookups run under the row-level security of the writer, so a row of another workspace is invisible and a cross-tenant id is refused like an unknown one. search_path ends with pg_temp.
-- Existence only: deleted, merged-away customers and archived tiers are accepted here (a row already stored must stay updatable, e.g. by the customer.merged rewrite); the service refuses new references to them. No guard lock is taken: the trigger only reads tables of other modules.
-- Out of scope: hard deletes of customers and tiers (both are soft-deleted or archived; no foreign key exists, so a hard delete leaves rows that fail closed in the reader).
-- Existing data: the migration scans and repairs nothing, the trigger fires on new writes only; rows that dangle today keep dangling until written again.
-- Grants: EXECUTE is revoked from PUBLIC (a trigger function needs no grant). customers and customer_tiers belong to module customers; plpgsql resolves them at run time, so the order of the modules does not matter for this migration.
-- +goose Up
CREATE FUNCTION kb_guard_scope_refs() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $f$
DECLARE
  ok boolean;
BEGIN
  IF NEW.target_type = 'article' THEN
    SELECT EXISTS (SELECT 1 FROM public.kb_articles t WHERE t.workspace_id = NEW.workspace_id AND t.id = NEW.target_id) INTO ok;
  ELSE
    SELECT EXISTS (SELECT 1 FROM public.kb_categories t WHERE t.workspace_id = NEW.workspace_id AND t.id = NEW.target_id) INTO ok;
  END IF;
  IF NOT ok THEN
    RAISE EXCEPTION 'ck_kb_audience_scopes_ref: the target of a scope must be a % of the same workspace', NEW.target_type
      USING ERRCODE = '23514', CONSTRAINT = 'ck_kb_audience_scopes_ref', DETAIL = 'target';
  END IF;
  IF NEW.scope_type = 'customer' THEN
    SELECT EXISTS (SELECT 1 FROM public.customers s WHERE s.workspace_id = NEW.workspace_id AND s.id = NEW.scope_id) INTO ok;
  ELSE
    SELECT EXISTS (SELECT 1 FROM public.customer_tiers s WHERE s.workspace_id = NEW.workspace_id AND s.id = NEW.scope_id) INTO ok;
  END IF;
  IF NOT ok THEN
    RAISE EXCEPTION 'ck_kb_audience_scopes_ref: the scope must be a % of the same workspace', NEW.scope_type
      USING ERRCODE = '23514', CONSTRAINT = 'ck_kb_audience_scopes_ref', DETAIL = 'scope';
  END IF;
  RETURN NULL;
END
$f$;

CREATE TRIGGER guard_scope_refs AFTER INSERT OR UPDATE OF workspace_id, target_type, target_id, scope_type, scope_id ON kb_audience_scopes FOR EACH ROW EXECUTE FUNCTION kb_guard_scope_refs();

REVOKE ALL ON FUNCTION kb_guard_scope_refs() FROM PUBLIC;
