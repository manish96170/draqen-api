-- +module: issues
-- +phase: expand
-- Owner: F04 (F04-U50, data-model 02 section 11 step 013, S1 and D-issues-14). Schema security with the four functions of 3.28.6, the trigger issues_security_guard (invariant 28)
-- and the restrictive RLS policy security_level_guard on issues. All four functions are STABLE and SECURITY INVOKER: they read the level, group, role and member tables of
-- the context workspace under the forced ws_isolation policy as the calling draqen_app session, so they can neither read nor leak another workspace, and a workspace argument
-- other than the context fails with 42501. They implement layer L1b only (3.28.6); team privacy (L1), the member-type ceiling (L2) and the permission plan (L3) stay with 01.
--   security.actor_context(ws, uid, member_type)  -> override, levels, lv_reporter, lv_assignees, lv_custadm, cust_admin_cust (the parameters of the fragment);
--   security.row_visible(ws, uid, member_type, issue_id) -> boolean: the fragment for one issue (batch jobs, rollup recompute, gates, tests; false when the issue is not visible to the
--       caller's RLS context or does not exist); never used on list paths;
--   security.level_member_users(level_id) -> setof uuid: the active internal users of the static members of a level (users, groups, roles), for previews, subscriber cleanup and fan-out;
--   security.viewer_scope(ws, uid) -> override, full_levels, mixed_levels (F22 R-5): full_levels are levels the viewer sees through a static member, mixed_levels those where only a
--       dynamic subject may match; the member type is read from workspace_members.
-- OPEN items of the PR: (1) $sec_override is approximated in the database: an active internal actor holds a direct allow row for security.level.override in role_permissions (no
-- role inheritance, no condition evaluation, which belong to the authz engine) AND (the base role is owner OR the setting security.admins_see_all, default true); view-as is not known to
-- the function, the caller must pass override = false in that case. (2) Archived levels keep matching (3.28.6 resolver: enforcement does not depend on is_active).
-- issues_security_guard: security_level_id may be set on insert or changed on update only while the session runs as the NOLOGIN role draqen_security_assign (SET LOCAL ROLE); the
-- new level must exist and be active. The mode roles hold NO table privilege in this unit (no grant is documented): the service units that use them add the grants (OPEN item of the PR).
-- security_level_guard (RESTRICTIVE, TO draqen_app): the row has no level, or the session is a member of draqen_security_override, or the level is in app.security_levels (comma
-- separated ids set by the request), or a dynamic arm of the level matches the user of app.user_id. The arms read security_level_members, issue_assignees and workspace_members.
-- Grants: USAGE on schema security and EXECUTE on the four functions for draqen_app only.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS security;

CREATE FUNCTION security.actor_context(p_ws uuid, p_uid uuid, p_member_type text)
RETURNS TABLE (override boolean, levels uuid[], lv_reporter uuid[], lv_assignees uuid[], lv_custadm uuid[], cust_admin_cust uuid)
LANGUAGE plpgsql STABLE SET search_path = pg_catalog, public AS $f$
DECLARE
  v_internal boolean := p_member_type = 'internal';
  v_groups uuid[];
  v_roles uuid[];
  v_owner boolean;
  v_holds boolean;
  v_admins boolean;
BEGIN
  IF p_ws IS DISTINCT FROM nullif(current_setting('app.workspace_id', true), '')::uuid THEN
    RAISE EXCEPTION 'security.actor_context: workspace is not the context workspace' USING ERRCODE = '42501';
  END IF;
  SELECT coalesce(array_agg(gm.group_id), '{}') INTO v_groups FROM public.group_members gm JOIN public.groups g ON g.workspace_id = gm.workspace_id AND g.id = gm.group_id
    WHERE gm.workspace_id = p_ws AND gm.user_id = p_uid AND g.archived_at IS NULL;
  SELECT coalesce(array_agg(DISTINCT x.role_id), '{}') INTO v_roles FROM (
    SELECT wm.role_id FROM public.workspace_members wm JOIN public.roles r ON r.workspace_id = wm.workspace_id AND r.id = wm.role_id
      WHERE wm.workspace_id = p_ws AND wm.user_id = p_uid AND wm.status = 'active' AND r.deleted_at IS NULL
    UNION
    SELECT ra.role_id FROM public.role_assignments ra JOIN public.roles r ON r.workspace_id = ra.workspace_id AND r.id = ra.role_id
      WHERE ra.workspace_id = p_ws AND ra.revoked_at IS NULL AND (ra.expires_at IS NULL OR ra.expires_at > now()) AND r.deleted_at IS NULL
        AND ((ra.subject_type = 'user' AND ra.user_id = p_uid) OR (ra.subject_type = 'group' AND ra.group_id = ANY (v_groups)))) x;
  levels := '{}';
  IF v_internal THEN
    SELECT coalesce(array_agg(DISTINCT m.level_id), '{}') INTO levels FROM public.security_level_members m
      WHERE m.workspace_id = p_ws AND ((m.subject_type = 'user' AND m.user_id = p_uid) OR (m.subject_type = 'group' AND m.group_id = ANY (v_groups)) OR (m.subject_type = 'role' AND m.role_id = ANY (v_roles)));
  END IF;
  SELECT coalesce(array_agg(m.level_id) FILTER (WHERE m.dynamic_kind = 'reporter'), '{}'), coalesce(array_agg(m.level_id) FILTER (WHERE m.dynamic_kind = 'assignees'), '{}'),
      coalesce(array_agg(m.level_id) FILTER (WHERE m.dynamic_kind = 'customer_admins_of_issue_customer'), '{}')
    INTO lv_reporter, lv_assignees, lv_custadm FROM public.security_level_members m WHERE m.workspace_id = p_ws AND m.subject_type = 'dynamic';
  cust_admin_cust := NULL;
  IF p_member_type = 'customer' THEN
    SELECT wm.customer_id INTO cust_admin_cust FROM public.workspace_members wm
      WHERE wm.workspace_id = p_ws AND wm.user_id = p_uid AND wm.member_type = 'customer' AND wm.status = 'active'
        AND EXISTS (SELECT 1 FROM public.roles r WHERE r.workspace_id = p_ws AND r.id = ANY (v_roles) AND r.system_key = 'customer_admin');
  END IF;
  IF cust_admin_cust IS NULL THEN
    lv_custadm := '{}';
  END IF;
  SELECT EXISTS (SELECT 1 FROM public.roles r WHERE r.workspace_id = p_ws AND r.id = ANY (v_roles) AND r.system_key = 'owner') INTO v_owner;
  SELECT v_internal AND EXISTS (SELECT 1 FROM public.role_permissions rp WHERE rp.workspace_id = p_ws AND rp.role_id = ANY (v_roles) AND rp.permission = 'security.level.override'
    AND rp.effect = 'allow' AND rp.scope_type = 'workspace' AND rp.orphaned_at IS NULL) INTO v_holds;
  SELECT coalesce((SELECT (s.value #>> '{}')::boolean FROM public.settings s WHERE s.workspace_id = p_ws AND s.scope_type = 'workspace' AND s.scope_id = p_ws AND s.key = 'security.admins_see_all'), true) INTO v_admins;
  override := v_holds AND (v_owner OR v_admins);
  RETURN NEXT;
END
$f$;

CREATE FUNCTION security.row_visible(p_ws uuid, p_uid uuid, p_member_type text, p_issue uuid) RETURNS boolean LANGUAGE plpgsql STABLE SET search_path = pg_catalog, public AS $f$
DECLARE
  c record;
  i record;
BEGIN
  SELECT * INTO c FROM security.actor_context(p_ws, p_uid, p_member_type);
  SELECT x.security_level_id, x.reporter_id, x.assignee_id, x.customer_id INTO i FROM public.issues x WHERE x.workspace_id = p_ws AND x.id = p_issue;
  IF NOT FOUND THEN
    RETURN false;
  END IF;
  RETURN c.override OR i.security_level_id IS NULL OR i.security_level_id = ANY (c.levels)
    OR (i.security_level_id = ANY (c.lv_reporter) AND i.reporter_id = p_uid)
    OR (i.security_level_id = ANY (c.lv_assignees) AND (i.assignee_id = p_uid OR EXISTS (SELECT 1 FROM public.issue_assignees ia WHERE ia.workspace_id = p_ws AND ia.issue_id = p_issue AND ia.user_id = p_uid)))
    OR (i.security_level_id = ANY (c.lv_custadm) AND i.customer_id = c.cust_admin_cust);
END
$f$;

CREATE FUNCTION security.level_member_users(p_level uuid) RETURNS SETOF uuid LANGUAGE sql STABLE SET search_path = pg_catalog, public AS $f$
  SELECT m.user_id FROM public.security_level_members m JOIN public.workspace_members wm ON wm.workspace_id = m.workspace_id AND wm.user_id = m.user_id
    WHERE m.level_id = p_level AND m.subject_type = 'user' AND wm.status = 'active' AND wm.member_type = 'internal'
  UNION
  SELECT gm.user_id FROM public.security_level_members m JOIN public.groups g ON g.workspace_id = m.workspace_id AND g.id = m.group_id AND g.archived_at IS NULL
    JOIN public.group_members gm ON gm.workspace_id = g.workspace_id AND gm.group_id = g.id JOIN public.workspace_members wm ON wm.workspace_id = gm.workspace_id AND wm.user_id = gm.user_id
    WHERE m.level_id = p_level AND m.subject_type = 'group' AND wm.status = 'active' AND wm.member_type = 'internal'
  UNION
  SELECT wm.user_id FROM public.security_level_members m JOIN public.roles r ON r.workspace_id = m.workspace_id AND r.id = m.role_id AND r.deleted_at IS NULL
    JOIN public.workspace_members wm ON wm.workspace_id = m.workspace_id AND wm.status = 'active' AND wm.member_type = 'internal'
    WHERE m.level_id = p_level AND m.subject_type = 'role' AND (wm.role_id = r.id OR EXISTS (SELECT 1 FROM public.role_assignments ra WHERE ra.workspace_id = wm.workspace_id AND ra.role_id = r.id
      AND ra.revoked_at IS NULL AND (ra.expires_at IS NULL OR ra.expires_at > now()) AND ((ra.subject_type = 'user' AND ra.user_id = wm.user_id)
        OR (ra.subject_type = 'group' AND EXISTS (SELECT 1 FROM public.group_members g2 WHERE g2.workspace_id = wm.workspace_id AND g2.group_id = ra.group_id AND g2.user_id = wm.user_id)))))
$f$;

CREATE FUNCTION security.viewer_scope(p_ws uuid, p_uid uuid) RETURNS TABLE (override boolean, full_levels uuid[], mixed_levels uuid[]) LANGUAGE plpgsql STABLE SET search_path = pg_catalog, public AS $f$
DECLARE
  c record;
  v_type text;
BEGIN
  SELECT wm.member_type INTO v_type FROM public.workspace_members wm WHERE wm.workspace_id = p_ws AND wm.user_id = p_uid;
  SELECT * INTO c FROM security.actor_context(p_ws, p_uid, coalesce(v_type, 'customer'));
  override := c.override;
  full_levels := c.levels;
  SELECT coalesce(array_agg(DISTINCT l), '{}') INTO mixed_levels FROM unnest(c.lv_reporter || c.lv_assignees || c.lv_custadm) l WHERE NOT (l = ANY (c.levels));
  RETURN NEXT;
END
$f$;

CREATE FUNCTION issues.trg_security_guard() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF TG_OP = 'INSERT' AND NEW.security_level_id IS NULL THEN
    RETURN NEW;
  END IF;
  IF TG_OP = 'UPDATE' AND NEW.security_level_id IS NOT DISTINCT FROM OLD.security_level_id THEN
    RETURN NEW;
  END IF;
  IF current_user <> 'draqen_security_assign' THEN
    RAISE EXCEPTION 'security_level_id can only be set as draqen_security_assign' USING ERRCODE = '42501';
  END IF;
  IF NEW.security_level_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM public.security_levels l WHERE l.workspace_id = NEW.workspace_id AND l.id = NEW.security_level_id AND l.is_active) THEN
    RAISE EXCEPTION 'security level % does not exist or is archived', NEW.security_level_id USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER issues_security_guard BEFORE INSERT OR UPDATE OF security_level_id ON issues FOR EACH ROW EXECUTE FUNCTION issues.trg_security_guard();

CREATE POLICY security_level_guard ON issues AS RESTRICTIVE TO draqen_app USING (
  security_level_id IS NULL
  OR pg_has_role(current_user, 'draqen_security_override', 'member')
  OR security_level_id = ANY (string_to_array(coalesce(nullif(current_setting('app.security_levels', true), ''), ''), ',')::uuid[])
  OR (reporter_id = nullif(current_setting('app.user_id', true), '')::uuid AND EXISTS (SELECT 1 FROM security_level_members m
      WHERE m.workspace_id = issues.workspace_id AND m.level_id = issues.security_level_id AND m.subject_type = 'dynamic' AND m.dynamic_kind = 'reporter'))
  OR (EXISTS (SELECT 1 FROM security_level_members m WHERE m.workspace_id = issues.workspace_id AND m.level_id = issues.security_level_id AND m.subject_type = 'dynamic' AND m.dynamic_kind = 'assignees')
      AND (assignee_id = nullif(current_setting('app.user_id', true), '')::uuid OR EXISTS (SELECT 1 FROM issue_assignees ia
        WHERE ia.workspace_id = issues.workspace_id AND ia.issue_id = issues.id AND ia.user_id = nullif(current_setting('app.user_id', true), '')::uuid)))
  OR (customer_id IS NOT NULL AND EXISTS (SELECT 1 FROM security_level_members m WHERE m.workspace_id = issues.workspace_id AND m.level_id = issues.security_level_id
      AND m.subject_type = 'dynamic' AND m.dynamic_kind = 'customer_admins_of_issue_customer')
      AND customer_id = (SELECT wm.customer_id FROM workspace_members wm WHERE wm.workspace_id = issues.workspace_id AND wm.user_id = nullif(current_setting('app.user_id', true), '')::uuid
        AND wm.member_type = 'customer' AND wm.status = 'active' AND EXISTS (SELECT 1 FROM roles r WHERE r.workspace_id = wm.workspace_id AND r.id = wm.role_id AND r.system_key = 'customer_admin'))));

REVOKE ALL ON FUNCTION issues.trg_security_guard() FROM PUBLIC;
REVOKE ALL ON FUNCTION security.actor_context(uuid, uuid, text), security.row_visible(uuid, uuid, text, uuid), security.level_member_users(uuid), security.viewer_scope(uuid, uuid) FROM PUBLIC;
GRANT USAGE ON SCHEMA security TO draqen_app, draqen_worker;
GRANT EXECUTE ON FUNCTION security.actor_context(uuid, uuid, text), security.row_visible(uuid, uuid, text, uuid), security.level_member_users(uuid), security.viewer_scope(uuid, uuid) TO draqen_app;
