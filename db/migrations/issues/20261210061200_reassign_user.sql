-- +module: issues
-- +phase: expand
-- Owner: F04 (F04-U50, data-model 02 section 11 step 012, section 8c). issues.reassign_user(workspace, from_user, to_user, batch): rewrites every user reference column of domain 02
-- listed in 8c from one user to another and returns {"columns": {"table.column": rows}, "done": boolean}. Called by the placeholder merge and offboarding of module identity
-- (01 section 11) and by the GDPR tooling; one call handles at most p_batch rows per column inside the caller's transaction and the caller repeats it until done is true
-- (idempotent: a rerun finds nothing left). The rows of 8c and how they are handled:
--   plain columns (issues.created_by_id, reporter_id, triaged_by_id, archived_by_id and deleted_by_id, components, labels, relations, attachments, files, comments, checklist items,
--   worklogs, templates, text versions, undo entries, merges, security rows, mentions.actor_id and issue_assignees.added_by_id) are repointed; polymorphic columns only where the
--   type column says user (comments: user or customer);
--   issue_assignees.user_id and issue_subscribers.user_id (primary key parts) merge duplicates (the primary flag moves to the target, an unsubscribed row wins);
--   reactions, mentions, issue_drafts and the security level owners and members drop the source row that would collide with a row of the target;
--   issues.custom: values equal to the user id and arrays holding it are rewritten (every key; no read of custom_field_defs); external_refs rows of entity_type user are repointed;
--   issues.assignee_id is re-derived from issue_assignees by the assignee trigger; issue_events is NOT rewritten (immutable, D-issues-9).
-- SECURITY DEFINER, owner draqen_definer: the attribution columns are not writable by draqen_app, so the function holds the column grants below. It takes the workspace as an
-- argument (the 01 contract) and refuses any value other than the context workspace (42501). Preconditions of 01 11.1, all answered with 22023 (reassign_precondition_failed):
-- from and to are two different users, each has a workspace_members row in the context workspace (the source may be a placeholder or a removed member), both rows have the same
-- member type, and the target member is active. For that read the definer holds a column-only SELECT on workspace_members (workspace_id, user_id, member_type, status).
-- NO CALLER AUTHORIZATION: the function checks the workspace and the preconditions only. EXECUTE is granted to draqen_app and the owner, so any code running as draqen_app in the
-- workspace can call it; the caller (identity.reassign_user, the offboarding flow, the GDPR tooling) must have authorized the merge before it calls (member.merge or member.remove).
-- Grants: EXECUTE for draqen_app and draqen_definer (the owner) only.
-- +goose Up
CREATE FUNCTION issues.reassign_user(p_workspace_id uuid, p_from uuid, p_to uuid, p_batch int DEFAULT 5000) RETURNS jsonb LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  v_counts jsonb := '{}';
  v_all boolean := true;
  v_n int;
  v_from_type text;
  v_to_type text;
  v_to_status text;
BEGIN
  IF p_workspace_id IS DISTINCT FROM nullif(current_setting('app.workspace_id', true), '')::uuid THEN
    RAISE EXCEPTION 'issues.reassign_user: workspace is not the context workspace' USING ERRCODE = '42501';
  END IF;
  IF p_from IS NULL OR p_to IS NULL OR p_from = p_to OR p_batch IS NULL OR p_batch < 1 THEN
    RAISE EXCEPTION 'reassign_precondition_failed: from and to must be two users and the batch positive' USING ERRCODE = '22023';
  END IF;
  SELECT m.member_type INTO v_from_type FROM public.workspace_members m WHERE m.workspace_id = p_workspace_id AND m.user_id = p_from;
  SELECT m.member_type, m.status INTO v_to_type, v_to_status FROM public.workspace_members m WHERE m.workspace_id = p_workspace_id AND m.user_id = p_to;
  IF v_from_type IS NULL OR v_to_type IS NULL OR v_from_type <> v_to_type OR v_to_status <> 'active' THEN
    RAISE EXCEPTION 'reassign_precondition_failed: both users need a membership of the same type and the target must be active' USING ERRCODE = '22023';
  END IF;
  UPDATE public.issues SET created_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.issues x WHERE x.workspace_id = p_workspace_id AND x.created_by_id = p_from AND x.created_by_type = 'user' LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('issues.created_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.issues SET reporter_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.issues x WHERE x.workspace_id = p_workspace_id AND x.reporter_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('issues.reporter_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.issues SET triaged_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.issues x WHERE x.workspace_id = p_workspace_id AND x.triaged_by_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('issues.triaged_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.issues SET archived_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.issues x WHERE x.workspace_id = p_workspace_id AND x.archived_by_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('issues.archived_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.issues SET deleted_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.issues x WHERE x.workspace_id = p_workspace_id AND x.deleted_by_id = p_from AND x.deleted_by_type = 'user' LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('issues.deleted_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.components SET lead_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.components x WHERE x.workspace_id = p_workspace_id AND x.lead_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('components.lead_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.components SET default_assignee_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.components x WHERE x.workspace_id = p_workspace_id AND x.default_assignee_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('components.default_assignee_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.issue_labels SET created_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.issue_labels x WHERE x.workspace_id = p_workspace_id AND x.created_by_id = p_from AND x.created_by_type = 'user' LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('issue_labels.created_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.issue_relations SET created_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.issue_relations x WHERE x.workspace_id = p_workspace_id AND x.created_by_id = p_from AND x.created_by_type = 'user' LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('issue_relations.created_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.attachments SET created_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.attachments x WHERE x.workspace_id = p_workspace_id AND x.created_by_id = p_from AND x.created_by_type = 'user' LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('attachments.created_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.files SET uploaded_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.files x WHERE x.workspace_id = p_workspace_id AND x.uploaded_by_id = p_from AND x.uploaded_by_type = 'user' LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('files.uploaded_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.comments SET author_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.comments x WHERE x.workspace_id = p_workspace_id AND x.author_id = p_from AND x.author_type IN ('user', 'customer') LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('comments.author_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.comments SET resolved_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.comments x WHERE x.workspace_id = p_workspace_id AND x.resolved_by_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('comments.resolved_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.comments SET deleted_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.comments x WHERE x.workspace_id = p_workspace_id AND x.deleted_by_id = p_from AND x.deleted_by_type = 'user' LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('comments.deleted_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.checklist_items SET assignee_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.checklist_items x WHERE x.workspace_id = p_workspace_id AND x.assignee_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('checklist_items.assignee_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.checklist_items SET done_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.checklist_items x WHERE x.workspace_id = p_workspace_id AND x.done_by_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('checklist_items.done_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.worklogs SET user_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.worklogs x WHERE x.workspace_id = p_workspace_id AND x.user_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('worklogs.user_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.issue_templates SET owner_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.issue_templates x WHERE x.workspace_id = p_workspace_id AND x.owner_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('issue_templates.owner_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.issue_text_versions SET editor_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.issue_text_versions x WHERE x.workspace_id = p_workspace_id AND x.editor_id = p_from AND x.editor_type = 'user' LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('issue_text_versions.editor_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.issue_undo_entries SET actor_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.issue_undo_entries x WHERE x.workspace_id = p_workspace_id AND x.actor_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('issue_undo_entries.actor_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.issue_merges SET merged_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.issue_merges x WHERE x.workspace_id = p_workspace_id AND x.merged_by_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('issue_merges.merged_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.issue_assignees SET added_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.issue_assignees x WHERE x.workspace_id = p_workspace_id AND x.added_by_id = p_from AND x.added_by_type = 'user' LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('issue_assignees.added_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.security_levels SET created_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.security_levels x WHERE x.workspace_id = p_workspace_id AND x.created_by_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('security_levels.created_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.security_level_members SET added_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.security_level_members x WHERE x.workspace_id = p_workspace_id AND x.added_by_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('security_level_members.added_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.security_level_owners SET created_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.security_level_owners x WHERE x.workspace_id = p_workspace_id AND x.created_by_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('security_level_owners.created_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.security_default_rules SET created_by_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.security_default_rules x WHERE x.workspace_id = p_workspace_id AND x.created_by_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('security_default_rules.created_by_id', v_n);
  v_all := v_all AND v_n < p_batch;
  UPDATE public.mentions SET actor_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.mentions x WHERE x.workspace_id = p_workspace_id AND x.actor_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('mentions.actor_id', v_n);
  v_all := v_all AND v_n < p_batch;
  -- issues.custom: every value equal to the user id, and every array that holds it. A user id is a uuid, so no field of another type can hold it by chance; scanning the values
  -- instead of reading custom_field_defs keeps the definer free of any privilege on config tables.
  WITH hit AS (
    SELECT i.id, jsonb_object_agg(e.key, CASE WHEN jsonb_typeof(e.value) = 'array'
        THEN (SELECT jsonb_agg(DISTINCT CASE WHEN a = to_jsonb(p_from::text) THEN to_jsonb(p_to::text) ELSE a END) FROM jsonb_array_elements(e.value) a) ELSE to_jsonb(p_to::text) END) AS patch
    FROM public.issues i
    CROSS JOIN LATERAL jsonb_each(i.custom) e
    WHERE i.workspace_id = p_workspace_id AND (e.value = to_jsonb(p_from::text) OR (jsonb_typeof(e.value) = 'array' AND e.value @> jsonb_build_array(p_from::text)))
    GROUP BY i.id LIMIT p_batch)
  UPDATE public.issues i SET custom = i.custom || hit.patch FROM hit WHERE i.workspace_id = p_workspace_id AND i.id = hit.id;
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('issues.custom', v_n);
  v_all := v_all AND v_n < p_batch;

  -- issue_assignees.user_id: the target keeps its row, the primary flag moves to it, the source row is dropped; otherwise the row is repointed
  UPDATE public.issue_assignees a SET is_primary = false FROM public.issue_assignees t
    WHERE a.workspace_id = p_workspace_id AND a.user_id = p_from AND a.is_primary AND t.issue_id = a.issue_id AND t.user_id = p_to;
  UPDATE public.issue_assignees t SET is_primary = true FROM public.issue_assignees a
    WHERE t.workspace_id = p_workspace_id AND t.user_id = p_to AND a.issue_id = t.issue_id AND a.user_id = p_from AND NOT a.is_primary AND NOT EXISTS (
      SELECT 1 FROM public.issue_assignees o WHERE o.issue_id = t.issue_id AND o.is_primary) ;
  DELETE FROM public.issue_assignees a USING public.issue_assignees t WHERE a.workspace_id = p_workspace_id AND a.user_id = p_from AND t.issue_id = a.issue_id AND t.user_id = p_to;
  UPDATE public.issue_assignees SET user_id = p_to WHERE workspace_id = p_workspace_id AND (issue_id, user_id) IN (
    SELECT x.issue_id, x.user_id FROM public.issue_assignees x WHERE x.workspace_id = p_workspace_id AND x.user_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('issue_assignees.user_id', v_n);
  v_all := v_all AND v_n < p_batch;

  -- issue_subscribers.user_id: duplicates merge, an unsubscribed row wins
  UPDATE public.issue_subscribers t SET state = 'unsubscribed' FROM public.issue_subscribers a
    WHERE t.workspace_id = p_workspace_id AND t.user_id = p_to AND a.issue_id = t.issue_id AND a.user_id = p_from AND a.state = 'unsubscribed';
  DELETE FROM public.issue_subscribers a USING public.issue_subscribers t WHERE a.workspace_id = p_workspace_id AND a.user_id = p_from AND t.issue_id = a.issue_id AND t.user_id = p_to;
  UPDATE public.issue_subscribers SET user_id = p_to WHERE workspace_id = p_workspace_id AND (issue_id, user_id) IN (
    SELECT x.issue_id, x.user_id FROM public.issue_subscribers x WHERE x.workspace_id = p_workspace_id AND x.user_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('issue_subscribers.user_id', v_n);
  v_all := v_all AND v_n < p_batch;

  -- reactions, mentions and drafts: a row that would collide with a row of the target is dropped, the rest is repointed
  DELETE FROM public.reactions a USING public.reactions t WHERE a.workspace_id = p_workspace_id AND a.user_id = p_from
    AND t.target_type = a.target_type AND t.target_id = a.target_id AND t.emoji = a.emoji AND t.user_id = p_to;
  UPDATE public.reactions SET user_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.reactions x WHERE x.workspace_id = p_workspace_id AND x.user_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('reactions.user_id', v_n);
  v_all := v_all AND v_n < p_batch;
  DELETE FROM public.mentions a USING public.mentions t WHERE a.workspace_id = p_workspace_id AND a.user_id = p_from AND t.entity_type = a.entity_type AND t.entity_id = a.entity_id AND t.user_id = p_to;
  UPDATE public.mentions SET user_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.mentions x WHERE x.workspace_id = p_workspace_id AND x.user_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('mentions.user_id', v_n);
  v_all := v_all AND v_n < p_batch;
  DELETE FROM public.issue_drafts a USING public.issue_drafts t WHERE a.workspace_id = p_workspace_id AND a.user_id = p_from AND t.instance_id = a.instance_id AND t.user_id = p_to;
  UPDATE public.issue_drafts SET user_id = p_to WHERE workspace_id = p_workspace_id AND id IN (SELECT x.id FROM public.issue_drafts x WHERE x.workspace_id = p_workspace_id AND x.user_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('issue_drafts.user_id', v_n);
  v_all := v_all AND v_n < p_batch;

  -- security level owners and members: the target keeps its own row of the same level (the partial uniques), the source row is dropped
  DELETE FROM public.security_level_members a USING public.security_level_members t WHERE a.workspace_id = p_workspace_id AND a.subject_type = 'user' AND a.user_id = p_from
    AND t.level_id = a.level_id AND t.subject_type = 'user' AND t.user_id = p_to;
  UPDATE public.security_level_members SET user_id = p_to WHERE workspace_id = p_workspace_id AND id IN (
    SELECT x.id FROM public.security_level_members x WHERE x.workspace_id = p_workspace_id AND x.subject_type = 'user' AND x.user_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('security_level_members.user_id', v_n);
  v_all := v_all AND v_n < p_batch;
  DELETE FROM public.security_level_owners a USING public.security_level_owners t WHERE a.workspace_id = p_workspace_id AND a.subject_type = 'user' AND a.user_id = p_from
    AND t.level_id = a.level_id AND t.subject_type = 'user' AND t.user_id = p_to;
  UPDATE public.security_level_owners SET user_id = p_to WHERE workspace_id = p_workspace_id AND id IN (
    SELECT x.id FROM public.security_level_owners x WHERE x.workspace_id = p_workspace_id AND x.subject_type = 'user' AND x.user_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('security_level_owners.user_id', v_n);
  v_all := v_all AND v_n < p_batch;

  UPDATE public.external_refs SET entity_id = p_to WHERE workspace_id = p_workspace_id AND id IN (
    SELECT x.id FROM public.external_refs x WHERE x.workspace_id = p_workspace_id AND x.entity_type = 'user' AND x.entity_id = p_from LIMIT p_batch);
  GET DIAGNOSTICS v_n = ROW_COUNT;
  v_counts := v_counts || jsonb_build_object('external_refs.entity_id', v_n);
  v_all := v_all AND v_n < p_batch;

  RETURN jsonb_build_object('columns', v_counts, 'done', v_all);
END
$f$;

REVOKE ALL ON FUNCTION issues.reassign_user(uuid, uuid, uuid, int) FROM PUBLIC;
-- no authorization inside the function: the callers authorize (see the header)
GRANT EXECUTE ON FUNCTION issues.reassign_user(uuid, uuid, uuid, int) TO draqen_app;

GRANT SELECT ON team_issue_counts, issue_stats TO draqen_definer;
GRANT SELECT (workspace_id, user_id, member_type, status) ON workspace_members TO draqen_definer;
GRANT INSERT ON team_issue_counts, issue_stats TO draqen_definer;
GRANT UPDATE (n) ON team_issue_counts TO draqen_definer;
GRANT UPDATE (child_count, child_done_count, comment_count, external_comment_count, attachment_count, customer_attachment_count, time_spent_s, updated_at) ON issue_stats TO draqen_definer;
GRANT SELECT, UPDATE (created_by_id, reporter_id, assignee_id, triaged_by_id, archived_by_id, deleted_by_id, custom) ON issues TO draqen_definer;
GRANT SELECT, DELETE, UPDATE (user_id, added_by_id, is_primary) ON issue_assignees TO draqen_definer;
GRANT SELECT, DELETE, UPDATE (user_id, state) ON issue_subscribers TO draqen_definer;
GRANT SELECT, UPDATE (lead_id, default_assignee_id) ON components TO draqen_definer;
GRANT SELECT, UPDATE (created_by_id) ON issue_labels, issue_relations, attachments TO draqen_definer;
GRANT SELECT, UPDATE (uploaded_by_id) ON files TO draqen_definer;
GRANT SELECT, UPDATE (author_id, resolved_by_id, deleted_by_id) ON comments TO draqen_definer;
GRANT SELECT, DELETE, UPDATE (user_id) ON reactions, issue_drafts TO draqen_definer;
GRANT SELECT, DELETE, UPDATE (user_id, actor_id) ON mentions TO draqen_definer;
GRANT SELECT, UPDATE (assignee_id, done_by_id) ON checklist_items TO draqen_definer;
GRANT SELECT, UPDATE (user_id) ON worklogs TO draqen_definer;
GRANT SELECT, UPDATE (owner_id) ON issue_templates TO draqen_definer;
GRANT SELECT, UPDATE (editor_id) ON issue_text_versions TO draqen_definer;
GRANT SELECT, UPDATE (actor_id) ON issue_undo_entries TO draqen_definer;
GRANT SELECT, UPDATE (merged_by_id) ON issue_merges TO draqen_definer;
GRANT SELECT, UPDATE (entity_id) ON external_refs TO draqen_definer;
GRANT SELECT, UPDATE (created_by_id) ON security_levels, security_default_rules TO draqen_definer;
GRANT SELECT, DELETE, UPDATE (user_id, added_by_id) ON security_level_members TO draqen_definer;
GRANT SELECT, DELETE, UPDATE (user_id, created_by_id) ON security_level_owners TO draqen_definer;
GRANT CREATE ON SCHEMA issues TO draqen_definer;
ALTER FUNCTION issues.reassign_user(uuid, uuid, uuid, int) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA issues FROM draqen_definer;
GRANT USAGE ON SCHEMA issues TO draqen_definer;
