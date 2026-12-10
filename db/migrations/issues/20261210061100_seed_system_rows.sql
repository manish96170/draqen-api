-- +module: issues
-- +phase: expand
-- Owner: F04 (F04-U50, data-model 02 section 11 step 011). The blueprint seed functions of domain 02 (section 7 and 3.28.8). They are CALLED by the blueprint application of module
-- config (F03) inside its transaction and are NOT run at migration time: this file inserts no row.
--   issues.seed_issue_types(workspace, blueprint)   the issue types and the parent and child rules of the blueprint (software, support, blank);
--   issues.seed_resolutions(workspace)              the five resolutions and the four triage decline reasons;
--   issues.seed_system_labels(workspace)            the system labels Migrated and Hidden from customers;
--   issues.seed_templates(workspace, blueprint)     the Bug report template (software) and the Customer ticket template (support), when their type exists;
--   issues.seed_security(workspace, payload)        the security.v1 slice of 3.28.8: levels, role and dynamic members, default rules (empty by default, P03.6).
-- Every function is idempotent (ON CONFLICT DO NOTHING; existing rows and existing levels are never touched), SECURITY INVOKER (the caller is draqen_app under the forced ws_isolation
-- policy, so a workspace other than the context fails the policy check) and returns the number of rows it created. The signatures are an OPEN item of the PR: the data model names
-- only issues.seed_security(...), and the call from module config is not specified. Ids come from gen_random_uuid(); the actor of the security rows is app.user_id.
-- The template documents use the editor JSON of ADR-007 (ProseMirror nodes, {schema:1, doc}); the node set and the template texts are an OPEN item (the data model gives the headings
-- only for the Bug report and no text for the Customer ticket).
-- Grants: EXECUTE for draqen_app only.
-- +goose Up
CREATE FUNCTION issues.seed_issue_types(p_ws uuid, p_blueprint text) RETURNS int LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_n int;
  v_r int;
BEGIN
  IF p_blueprint NOT IN ('software', 'support', 'blank') THEN
    RAISE EXCEPTION 'unknown blueprint %', p_blueprint USING ERRCODE = '22023';
  END IF;
  INSERT INTO public.issue_types (id, workspace_id, key, name, plural_name, level, allow_top_level, default_customer_visible, is_system, position)
    SELECT gen_random_uuid(), p_ws, v.key, jsonb_build_object('en', v.name), jsonb_build_object('en', v.plural), v.level, v.top, v.cust, true, v.pos
    FROM (VALUES ('epic', 'Epic', 'Epics', 2, true, false, 0, 'software'), ('issue', 'Issue', 'Issues', 1, true, false, 1, 'software'), ('bug', 'Bug', 'Bugs', 1, true, false, 2, 'software'),
      ('sub_issue', 'Sub-issue', 'Sub-issues', 0, false, false, 3, 'software'), ('issue', 'Issue', 'Issues', 1, true, false, 0, 'blank'), ('sub_issue', 'Sub-issue', 'Sub-issues', 0, false, false, 1, 'blank'),
      ('ticket', 'Ticket', 'Tickets', 1, true, true, 0, 'support'), ('incident', 'Incident', 'Incidents', 1, true, true, 1, 'support'), ('problem', 'Problem', 'Problems', 2, true, false, 2, 'support'),
      ('sub_issue', 'Sub-issue', 'Sub-issues', 0, false, false, 3, 'support')) AS v(key, name, plural, level, top, cust, pos, bp)
    WHERE v.bp = p_blueprint
    ON CONFLICT (workspace_id, key) DO NOTHING;
  GET DIAGNOSTICS v_n = ROW_COUNT;
  INSERT INTO public.issue_type_rules (workspace_id, parent_type_id, child_type_id)
    SELECT p_ws, p.id, c.id
    FROM (VALUES ('epic', 'issue', 'software'), ('epic', 'bug', 'software'), ('issue', 'sub_issue', 'software'), ('bug', 'sub_issue', 'software'), ('problem', 'ticket', 'support'),
      ('problem', 'incident', 'support'), ('ticket', 'sub_issue', 'support'), ('incident', 'sub_issue', 'support'), ('issue', 'sub_issue', 'blank')) AS r(parent, child, bp)
    JOIN public.issue_types p ON p.workspace_id = p_ws AND p.key = r.parent
    JOIN public.issue_types c ON c.workspace_id = p_ws AND c.key = r.child
    WHERE r.bp = p_blueprint
    ON CONFLICT DO NOTHING;
  GET DIAGNOSTICS v_r = ROW_COUNT;
  RETURN v_n + v_r;
END
$f$;

CREATE FUNCTION issues.seed_resolutions(p_ws uuid) RETURNS int LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_n int;
BEGIN
  INSERT INTO public.resolutions (id, workspace_id, kind, key, name, system_key, position)
    SELECT gen_random_uuid(), p_ws, v.kind, v.key, jsonb_build_object('en', v.name), v.system_key, v.pos
    FROM (VALUES ('resolution', 'fixed', 'Fixed', 'done', 0), ('resolution', 'wont_fix', 'Won''t fix', NULL, 1), ('resolution', 'duplicate', 'Duplicate', 'duplicate', 2),
      ('resolution', 'cannot_reproduce', 'Cannot reproduce', NULL, 3), ('resolution', 'done', 'Done', NULL, 4),
      ('decline_reason', 'out_of_scope', 'Out of scope', NULL, 0), ('decline_reason', 'spam', 'Spam', NULL, 1),
      ('decline_reason', 'not_enough_information', 'Not enough information', NULL, 2), ('decline_reason', 'duplicate', 'Duplicate', 'duplicate', 3)) AS v(kind, key, name, system_key, pos)
    ON CONFLICT (workspace_id, kind, key) DO NOTHING;
  GET DIAGNOSTICS v_n = ROW_COUNT;
  RETURN v_n;
END
$f$;

CREATE FUNCTION issues.seed_system_labels(p_ws uuid) RETURNS int LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_n int;
BEGIN
  INSERT INTO public.labels (id, workspace_id, name, color, is_system, system_key, is_customer_visible)
    SELECT gen_random_uuid(), p_ws, v.name, v.color, true, v.system_key, false
    FROM (VALUES ('Migrated', '#8b5cf6', 'migrated'), ('Hidden from customers', '#ef4444', 'hidden_from_customers')) AS v(name, color, system_key)
    WHERE NOT EXISTS (SELECT 1 FROM public.labels l WHERE l.workspace_id = p_ws AND l.system_key = v.system_key)
    ON CONFLICT DO NOTHING;
  GET DIAGNOSTICS v_n = ROW_COUNT;
  RETURN v_n;
END
$f$;

CREATE FUNCTION issues.seed_templates(p_ws uuid, p_blueprint text) RETURNS int LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_n int := 0;
  v_h text := '{"type":"heading","attrs":{"level":3},"content":[{"type":"text","text":"%s"}]},{"type":"paragraph"}';
BEGIN
  IF p_blueprint NOT IN ('software', 'support', 'blank') THEN
    RAISE EXCEPTION 'unknown blueprint %', p_blueprint USING ERRCODE = '22023';
  END IF;
  IF p_blueprint = 'software' THEN
    INSERT INTO public.issue_templates (id, workspace_id, issue_type_id, name, is_default_for_type, payload, sort_key)
      SELECT gen_random_uuid(), p_ws, t.id, 'Bug report', true,
        jsonb_build_object('schema', 1, 'title_template', '', 'description_json', jsonb_build_object('schema', 1, 'doc', ('{"type":"doc","content":[' || format(v_h, 'Steps to reproduce') || ',' || format(v_h, 'Expected') || ','
          || format(v_h, 'Actual') || ',' || format(v_h, 'Environment') || ']}')::jsonb), 'checklist', jsonb_build_array('Reproduced', 'Regression test added')), 'a'
      FROM public.issue_types t WHERE t.workspace_id = p_ws AND t.key = 'bug'
      ON CONFLICT DO NOTHING;
    GET DIAGNOSTICS v_n = ROW_COUNT;
  ELSIF p_blueprint = 'support' THEN
    INSERT INTO public.issue_templates (id, workspace_id, issue_type_id, name, is_default_for_type, payload, sort_key)
      SELECT gen_random_uuid(), p_ws, t.id, 'Customer ticket', false,
        jsonb_build_object('schema', 1, 'title_template', '', 'visibility', 'customer_shared', 'description_json', jsonb_build_object('schema', 1, 'doc', '{"type":"doc","content":[{"type":"paragraph"}]}'::jsonb)), 'a'
      FROM public.issue_types t WHERE t.workspace_id = p_ws AND t.key = 'ticket'
      ON CONFLICT DO NOTHING;
    GET DIAGNOSTICS v_n = ROW_COUNT;
  END IF;
  RETURN v_n;
END
$f$;

CREATE FUNCTION issues.seed_security(p_ws uuid, p_payload jsonb) RETURNS int LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_actor uuid := nullif(current_setting('app.user_id', true), '')::uuid;
  v_lvl jsonb;
  v_mem jsonb;
  v_rule jsonb;
  v_id uuid;
  v_n int := 0;
  v_k int;
BEGIN
  IF v_actor IS NULL THEN
    RAISE EXCEPTION 'issues.seed_security needs app.user_id' USING ERRCODE = '42501';
  END IF;
  FOR v_lvl IN SELECT jsonb_array_elements(coalesce(p_payload -> 'security_levels', '[]'::jsonb)) LOOP
    INSERT INTO public.security_levels (id, workspace_id, key, name, description, color, created_by_id)
      VALUES (gen_random_uuid(), p_ws, v_lvl ->> 'key', v_lvl -> 'name', v_lvl ->> 'description', coalesce(v_lvl ->> 'color', '#ef4444'), v_actor)
      ON CONFLICT (workspace_id, key) DO NOTHING RETURNING id INTO v_id;
    IF v_id IS NULL THEN
      CONTINUE;
    END IF;
    v_n := v_n + 1;
    FOR v_mem IN SELECT jsonb_array_elements(coalesce(v_lvl -> 'members', '[]'::jsonb)) LOOP
      IF v_mem ->> 'subject_type' = 'role' THEN
        INSERT INTO public.security_level_members (id, workspace_id, level_id, subject_type, role_id, added_by_id)
          SELECT gen_random_uuid(), p_ws, v_id, 'role', r.id, v_actor FROM public.roles r
          WHERE r.workspace_id = p_ws AND r.system_key = v_mem ->> 'role_key' AND r.member_type = 'internal' AND r.deleted_at IS NULL
          ON CONFLICT DO NOTHING;
      ELSE
        INSERT INTO public.security_level_members (id, workspace_id, level_id, subject_type, dynamic_kind, added_by_id)
          VALUES (gen_random_uuid(), p_ws, v_id, 'dynamic', v_mem ->> 'dynamic_kind', v_actor) ON CONFLICT DO NOTHING;
      END IF;
    END LOOP;
  END LOOP;
  FOR v_rule IN SELECT jsonb_array_elements(coalesce(p_payload -> 'security_default_rules', '[]'::jsonb)) LOOP
    IF v_rule ->> 'scope_type' = 'team' THEN
      INSERT INTO public.security_default_rules (id, workspace_id, scope_type, team_id, level_id, created_by_id)
        SELECT gen_random_uuid(), p_ws, 'team', t.id, l.id, v_actor FROM public.teams t, public.security_levels l
        WHERE t.workspace_id = p_ws AND t.key = v_rule ->> 'scope_key' AND l.workspace_id = p_ws AND l.key = v_rule ->> 'level_key' ON CONFLICT DO NOTHING;
    ELSE
      INSERT INTO public.security_default_rules (id, workspace_id, scope_type, issue_type_id, level_id, created_by_id)
        SELECT gen_random_uuid(), p_ws, 'issue_type', t.id, l.id, v_actor FROM public.issue_types t, public.security_levels l
        WHERE t.workspace_id = p_ws AND t.key = v_rule ->> 'scope_key' AND l.workspace_id = p_ws AND l.key = v_rule ->> 'level_key' ON CONFLICT DO NOTHING;
    END IF;
    GET DIAGNOSTICS v_k = ROW_COUNT;
    v_n := v_n + v_k;
  END LOOP;
  RETURN v_n;
END
$f$;

REVOKE ALL ON FUNCTION issues.seed_issue_types(uuid, text), issues.seed_resolutions(uuid), issues.seed_system_labels(uuid), issues.seed_templates(uuid, text), issues.seed_security(uuid, jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION issues.seed_issue_types(uuid, text), issues.seed_resolutions(uuid), issues.seed_system_labels(uuid), issues.seed_templates(uuid, text), issues.seed_security(uuid, jsonb) TO draqen_app;
