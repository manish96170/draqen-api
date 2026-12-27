-- +module: customers
-- +phase: expand
-- Owner: F14 counters (F14 spec 8.5 "Counters refresh", RULE-70), function written by lane A (unit QD-14, owner decision B96 option A: one SECURITY DEFINER function per privileged operation).
-- customers.issue_counts(workspace, customer ids) returns, for each given customer, the number of open issues and of open issues whose SLA state is breached. It counts ALL issues of the
-- customer, security-level issues included: the restrictive security_level_guard of issues is written TO draqen_app only, so the definer is not narrowed by the caller's visibility. That is
-- the point of the function: the cached customers.open_issue_count and breached_open_count are workspace facts, not what one viewer may see.
-- Semantics of the spec: open = status_category NOT IN ('completed', 'canceled'), deleted_at IS NULL (archived issues still count, as in the spec); breached = open and issue_support.sla_state =
-- 'breached' (the denormalised SLA state of the support item; the spec writes it as issues.sla_state, the column lives in issue_support). A customer without issues returns 0 and 0; an id that
-- is not a customer of the workspace also returns 0 and 0 (the caller joins to customers when it updates).
-- Rules: SECURITY DEFINER, owner draqen_definer (NOLOGIN), SET search_path = pg_catalog, pg_temp, schema-qualified objects, no dynamic SQL, EXECUTE for draqen_worker only (revoked from PUBLIC);
-- the workspace argument must be non-null and equal the context workspace (app.workspace_id), else 42501; at most 500 ids (22023 otherwise, the reconcile batch of RULE-70). The ws_isolation
-- policy still applies to the definer. The definer reads issues through its existing SELECT (issues.reassign_user, 20261210061200) and holds a column-only SELECT on issue_support, read only.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS customers;
REVOKE ALL ON SCHEMA customers FROM PUBLIC;
GRANT USAGE ON SCHEMA customers TO draqen_worker, draqen_definer;

GRANT SELECT (workspace_id, issue_id, sla_state) ON issue_support TO draqen_definer;

CREATE FUNCTION customers.issue_counts(p_ws uuid, p_customers uuid[]) RETURNS TABLE (r_customer uuid, r_open integer, r_breached integer)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  IF p_ws IS NULL OR p_ws IS DISTINCT FROM nullif(current_setting('app.workspace_id', true), '')::uuid THEN
    RAISE EXCEPTION 'customers.issue_counts: workspace is not the context workspace' USING ERRCODE = '42501';
  END IF;
  IF p_customers IS NULL OR cardinality(p_customers) > 500 THEN
    RAISE EXCEPTION 'customers.issue_counts: at most 500 customers' USING ERRCODE = '22023';
  END IF;
  RETURN QUERY
  SELECT c.id, coalesce(s.open_cnt, 0)::integer, coalesce(s.breached_cnt, 0)::integer
    FROM (SELECT DISTINCT u.id FROM unnest(p_customers) AS u(id) WHERE u.id IS NOT NULL) c
    LEFT JOIN (
      SELECT i.customer_id,
             count(*) AS open_cnt,
             count(*) FILTER (WHERE sp.sla_state = 'breached') AS breached_cnt
        FROM public.issues i
        LEFT JOIN public.issue_support sp ON sp.workspace_id = i.workspace_id AND sp.issue_id = i.id
       WHERE i.workspace_id = p_ws AND i.customer_id = ANY (p_customers) AND i.deleted_at IS NULL AND i.status_category NOT IN ('completed', 'canceled')
       GROUP BY i.customer_id) s ON s.customer_id = c.id;
END
$f$;

REVOKE ALL ON FUNCTION customers.issue_counts(uuid, uuid[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION customers.issue_counts(uuid, uuid[]) TO draqen_worker;

GRANT CREATE ON SCHEMA customers TO draqen_definer;
ALTER FUNCTION customers.issue_counts(uuid, uuid[]) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA customers FROM draqen_definer;
