-- One workspace of the issues fixture on top of the identity fixture (which creates the issue type it1 and the issues is1 and issue1) (:WS: is the workspace uuid; u1 is the owner, u2 the guest, u3 an internal member, t1 the team ENG). Ids are md5(workspace || tag)::uuid.
-- The statuses come from the identity fixture; the foreign keys into later modules (projects, cycles, customers, import jobs) are plain uuids because those keys do not exist yet.
INSERT INTO issue_types (id, workspace_id, key, name, plural_name, level, allow_top_level) VALUES
  (md5(':WS:' || 'it2')::uuid, ':WS:', 'sub_issue', '{"en": "Sub-issue"}', '{"en": "Sub-issues"}', 0, false);
INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id) VALUES (':WS:', md5(':WS:' || 't1')::uuid, md5(':WS:' || 'it2')::uuid, md5(':WS:' || 'wf1')::uuid);
INSERT INTO issue_type_rules (workspace_id, parent_type_id, child_type_id) VALUES (':WS:', md5(':WS:' || 'it1')::uuid, md5(':WS:' || 'it2')::uuid);
INSERT INTO resolutions (id, workspace_id, key, name) VALUES (md5(':WS:' || 'res1')::uuid, ':WS:', 'fixed', '{"en": "Fixed"}');
INSERT INTO team_counters (workspace_id, team_id, next_number) VALUES (':WS:', md5(':WS:' || 't1')::uuid, 5);
INSERT INTO labels (id, workspace_id, team_id, name, is_group) VALUES (md5(':WS:' || 'l1')::uuid, ':WS:', NULL, 'Frontend', false), (md5(':WS:' || 'l2')::uuid, ':WS:', NULL, 'Area', true);
INSERT INTO components (id, workspace_id, team_id, name, lead_id) VALUES (md5(':WS:' || 'c1')::uuid, ':WS:', md5(':WS:' || 't1')::uuid, 'API', md5(':WS:' || 'u1')::uuid);
INSERT INTO security_levels (id, workspace_id, key, name, created_by_id) VALUES (md5(':WS:' || 'sl1')::uuid, ':WS:', 'confidential', '{"en": "Confidential"}', md5(':WS:' || 'u1')::uuid);
INSERT INTO security_level_owners (id, workspace_id, level_id, subject_type, user_id, created_by_id) VALUES (md5(':WS:' || 'slo1')::uuid, ':WS:', md5(':WS:' || 'sl1')::uuid, 'user', md5(':WS:' || 'u1')::uuid, md5(':WS:' || 'u1')::uuid);
INSERT INTO security_level_members (id, workspace_id, level_id, subject_type, role_id, added_by_id) VALUES (md5(':WS:' || 'slm1')::uuid, ':WS:', md5(':WS:' || 'sl1')::uuid, 'role', md5(':WS:' || 'r_dev')::uuid, md5(':WS:' || 'u1')::uuid);
INSERT INTO security_default_rules (id, workspace_id, scope_type, team_id, level_id, created_by_id) VALUES (md5(':WS:' || 'sd1')::uuid, ':WS:', 'team', md5(':WS:' || 't2')::uuid, md5(':WS:' || 'sl1')::uuid, md5(':WS:' || 'u1')::uuid);
UPDATE issues SET created_by_id = md5(':WS:' || 'u1')::uuid, reporter_id = md5(':WS:' || 'u2')::uuid WHERE id = md5(':WS:' || 'is1')::uuid;
INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, created_by_id, reporter_id) VALUES
  (md5(':WS:' || 'is3')::uuid, ':WS:', md5(':WS:' || 't1')::uuid, 3, md5(':WS:' || 'it1')::uuid, 'Second', md5(':WS:' || 'st1')::uuid, 'backlog', 'c', md5(':WS:' || 'u1')::uuid, NULL);
INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, parent_id) VALUES
  (md5(':WS:' || 'is2')::uuid, ':WS:', md5(':WS:' || 't1')::uuid, 2, md5(':WS:' || 'it2')::uuid, 'Child', md5(':WS:' || 'st5')::uuid, 'unstarted', 'b', md5(':WS:' || 'is1')::uuid);
INSERT INTO issue_support (workspace_id, issue_id, team_id) VALUES (':WS:', md5(':WS:' || 'is1')::uuid, md5(':WS:' || 't1')::uuid);
INSERT INTO issue_assignees (workspace_id, issue_id, user_id) VALUES (':WS:', md5(':WS:' || 'is1')::uuid, md5(':WS:' || 'u3')::uuid);
INSERT INTO issue_labels (workspace_id, issue_id, label_id) VALUES (':WS:', md5(':WS:' || 'is1')::uuid, md5(':WS:' || 'l1')::uuid);
INSERT INTO issue_components (workspace_id, issue_id, component_id) VALUES (':WS:', md5(':WS:' || 'is1')::uuid, md5(':WS:' || 'c1')::uuid);
INSERT INTO issue_relations (id, workspace_id, issue_id, related_issue_id, type, created_by_type) VALUES (md5(':WS:' || 'rel1')::uuid, ':WS:', md5(':WS:' || 'is1')::uuid, md5(':WS:' || 'is3')::uuid, 'blocks', 'user');
INSERT INTO issue_subscribers (workspace_id, issue_id, user_id) VALUES (':WS:', md5(':WS:' || 'is1')::uuid, md5(':WS:' || 'u1')::uuid);
INSERT INTO checklist_items (id, workspace_id, issue_id, text, sort_key) VALUES (md5(':WS:' || 'ck1')::uuid, ':WS:', md5(':WS:' || 'is1')::uuid, 'Reproduce', 'a');
INSERT INTO files (id, workspace_id, storage_key, filename, mime_type, size_bytes, uploaded_by_type, uploaded_by_id) VALUES (md5(':WS:' || 'f1')::uuid, ':WS:', 'ws/:WS:/f1', 'a.png', 'image/png', 10, 'user', md5(':WS:' || 'u1')::uuid);
INSERT INTO comments (id, workspace_id, issue_id, author_id, visibility, body_json, body_text) VALUES
  (md5(':WS:' || 'cm1')::uuid, ':WS:', md5(':WS:' || 'is1')::uuid, md5(':WS:' || 'u1')::uuid, 'external', '{"schema": 1}', 'visible'),
  (md5(':WS:' || 'cm2')::uuid, ':WS:', md5(':WS:' || 'is1')::uuid, md5(':WS:' || 'u1')::uuid, 'internal', '{"schema": 1}', 'internal note');
INSERT INTO attachments (id, workspace_id, issue_id, file_id, visibility) VALUES (md5(':WS:' || 'at1')::uuid, ':WS:', md5(':WS:' || 'is1')::uuid, md5(':WS:' || 'f1')::uuid, 'customer'),
  (md5(':WS:' || 'at2')::uuid, ':WS:', md5(':WS:' || 'is1')::uuid, md5(':WS:' || 'f1')::uuid, 'internal');
INSERT INTO reactions (id, workspace_id, issue_id, target_type, target_id, user_id, emoji) VALUES (md5(':WS:' || 're1')::uuid, ':WS:', md5(':WS:' || 'is1')::uuid, 'comment', md5(':WS:' || 'cm1')::uuid, md5(':WS:' || 'u1')::uuid, '+1');
INSERT INTO mentions (workspace_id, entity_type, entity_id, issue_id, user_id, visibility) VALUES (':WS:', 'comment', md5(':WS:' || 'cm1')::uuid, md5(':WS:' || 'is1')::uuid, md5(':WS:' || 'u3')::uuid, 'external');
INSERT INTO worklogs (id, workspace_id, issue_id, user_id, started_on, seconds, is_customer_visible) VALUES (md5(':WS:' || 'wl1')::uuid, ':WS:', md5(':WS:' || 'is1')::uuid, md5(':WS:' || 'u3')::uuid, current_date, 600, false),
  (md5(':WS:' || 'wl2')::uuid, ':WS:', md5(':WS:' || 'is1')::uuid, md5(':WS:' || 'u3')::uuid, current_date, 300, true);
INSERT INTO issue_drafts (id, workspace_id, user_id, team_id, instance_id, payload) VALUES (md5(':WS:' || 'dr1')::uuid, ':WS:', md5(':WS:' || 'u1')::uuid, md5(':WS:' || 't1')::uuid, md5(':WS:' || 'inst1')::uuid, '{"schema": 1}');
INSERT INTO issue_templates (id, workspace_id, team_id, issue_type_id, name, payload, sort_key) VALUES (md5(':WS:' || 'tp1')::uuid, ':WS:', NULL, md5(':WS:' || 'it1')::uuid, 'Bug report', '{"schema": 1}', 'a');
INSERT INTO issue_merges (id, workspace_id, source_issue_id, target_issue_id, change_group_id, moved, merged_by_id, undo_until) VALUES
  (md5(':WS:' || 'mg1')::uuid, ':WS:', md5(':WS:' || 'is3')::uuid, md5(':WS:' || 'is1')::uuid, md5(':WS:' || 'cg1')::uuid, '{"v": 1}', md5(':WS:' || 'u1')::uuid, now() + interval '1 day');
INSERT INTO issue_text_versions (id, workspace_id, issue_id, field, seq, body_json, reason) VALUES (md5(':WS:' || 'tv1')::uuid, ':WS:', md5(':WS:' || 'is1')::uuid, 'description', 1, '{"schema": 1}', 'edit');
INSERT INTO issue_undo_entries (id, workspace_id, change_group_id, issue_id, actor_id, op, before) VALUES (md5(':WS:' || 'un1')::uuid, ':WS:', md5(':WS:' || 'cg1')::uuid, md5(':WS:' || 'is1')::uuid, md5(':WS:' || 'u1')::uuid, 'status', '{"schema": 1}');
INSERT INTO external_refs (id, workspace_id, entity_type, entity_id, source, external_id, external_key) VALUES (md5(':WS:' || 'er1')::uuid, ':WS:', 'issue', md5(':WS:' || 'is1')::uuid, 'linear', 'lin-1', 'ENG-1');
INSERT INTO issue_events (id, workspace_id, issue_id, team_id, type, actor_type, actor_id, change_group_id, sync_id, visibility) VALUES
  (md5(':WS:' || 'ev1')::uuid, ':WS:', md5(':WS:' || 'is1')::uuid, md5(':WS:' || 't1')::uuid, 'issue.created', 'user', md5(':WS:' || 'u1')::uuid, md5(':WS:' || 'cg1')::uuid, 1, 'customer'),
  (md5(':WS:' || 'ev2')::uuid, ':WS:', md5(':WS:' || 'is1')::uuid, md5(':WS:' || 't1')::uuid, 'comment.created', 'user', md5(':WS:' || 'u1')::uuid, md5(':WS:' || 'cg1')::uuid, 2, 'internal');
