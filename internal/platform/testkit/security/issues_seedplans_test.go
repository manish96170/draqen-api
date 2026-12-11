//go:build dbtest

package security

// Plan statements of the issues tenant tables: one real INSERT of a new row for the context workspace. Parents are the rows of the identity prerequisite (the issue type it1, the issues is1) and of the
// issues prerequisite (a label and a component), or a CTE that creates a new one. The owner step runs them, so the restrictive member-type guards (TO draqen_app) do not apply to the seed.
const (
	newNum = `(floor(random() * 1000000000) + 1000)::bigint`
)

func newIssueCTE(name string) string {
	return `WITH ` + name + ` AS (INSERT INTO public.issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("t1") + `, ` + newNum + `, ` + pid("it1") + `, 'p', ` + pid("st1") + `, 'backlog', 'z') RETURNING id) `
}

func newLevelCTE(name string) string {
	return `WITH ` + name + ` AS (INSERT INTO public.security_levels (id, workspace_id, key, name, created_by_id) VALUES (gen_random_uuid(), ` + w0 + `, 'k' || substr(` + rnd + `, 1, 12), '{"en":"x"}', ` + user1 + `::uuid` + `) RETURNING id) `
}

var issuesPlans = map[string]string{
	"issue_types": `INSERT INTO public.issue_types (id, workspace_id, key, name, plural_name) VALUES (gen_random_uuid(), ` + w0 + `, 'k' || substr(` + rnd + `, 1, 12), '{"en":"x"}', '{"en":"x"}')`,
	"issue_type_rules": `WITH a AS (INSERT INTO public.issue_types (id, workspace_id, key, name, plural_name) VALUES (gen_random_uuid(), ` + w0 + `, 'a' || substr(` + rnd + `, 1, 12), '{"en":"x"}', '{"en":"x"}') RETURNING id), ` +
		`b AS (INSERT INTO public.issue_types (id, workspace_id, key, name, plural_name) VALUES (gen_random_uuid(), ` + w0 + `, 'b' || substr(` + rnd + `, 1, 12), '{"en":"x"}', '{"en":"x"}') RETURNING id) ` +
		`INSERT INTO public.issue_type_rules (workspace_id, parent_type_id, child_type_id) SELECT ` + w0 + `, a.id, b.id FROM a, b`,
	"resolutions":            `INSERT INTO public.resolutions (id, workspace_id, key, name) VALUES (gen_random_uuid(), ` + w0 + `, 'k' || substr(` + rnd + `, 1, 12), '{"en":"x"}')`,
	"team_counters":          cte("t", "teams", "key, name, sort_key", newKey+`, 'p', 'a'`) + `INSERT INTO public.team_counters (workspace_id, team_id) SELECT ` + w0 + `, id FROM t`,
	"team_issue_counts":      cte("t", "teams", "key, name, sort_key", newKey+`, 'p', 'a'`) + `INSERT INTO public.team_issue_counts (workspace_id, team_id, status_category, n) SELECT ` + w0 + `, id, 'backlog', 0 FROM t`,
	"labels":                 `INSERT INTO public.labels (id, workspace_id, name) VALUES (gen_random_uuid(), ` + w0 + `, ` + rnd + `)`,
	"components":             `INSERT INTO public.components (id, workspace_id, team_id, name) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("t1") + `, ` + rnd + `)`,
	"security_levels":        `INSERT INTO public.security_levels (id, workspace_id, key, name, created_by_id) VALUES (gen_random_uuid(), ` + w0 + `, 'k' || substr(` + rnd + `, 1, 12), '{"en":"x"}', ` + user1 + `::uuid` + `)`,
	"security_level_owners":  newLevelCTE("l") + `INSERT INTO public.security_level_owners (id, workspace_id, level_id, subject_type, user_id, created_by_id) SELECT gen_random_uuid(), ` + w0 + `, id, 'user', ` + user1 + `::uuid` + `, ` + user1 + `::uuid` + ` FROM l`,
	"security_level_members": newLevelCTE("l") + `INSERT INTO public.security_level_members (id, workspace_id, level_id, subject_type, role_id, added_by_id) SELECT gen_random_uuid(), ` + w0 + `, id, 'role', ` + pid("r_dev") + `, ` + user1 + `::uuid` + ` FROM l`,
	"security_default_rules": newLevelCTE("l") + `, t AS (INSERT INTO public.teams (id, workspace_id, key, name, sort_key) VALUES (gen_random_uuid(), ` + w0 + `, ` + newKey + `, 'p', 'a') RETURNING id) ` +
		`INSERT INTO public.security_default_rules (id, workspace_id, scope_type, team_id, level_id, created_by_id) SELECT gen_random_uuid(), ` + w0 + `, 'team', t.id, l.id, ` + user1 + `::uuid` + ` FROM l, t`,
	"issues":           `INSERT INTO public.issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("t1") + `, ` + newNum + `, ` + pid("it1") + `, 'p', ` + pid("st1") + `, 'backlog', 'z')`,
	"issue_support":    newIssueCTE("i") + `INSERT INTO public.issue_support (workspace_id, issue_id, team_id) SELECT ` + w0 + `, id, ` + pid("t1") + ` FROM i`,
	"issue_stats":      newIssueCTE("i") + `INSERT INTO public.issue_stats (workspace_id, issue_id) SELECT ` + w0 + `, id FROM i ON CONFLICT (issue_id) DO NOTHING`,
	"issue_assignees":  newIssueCTE("i") + `INSERT INTO public.issue_assignees (workspace_id, issue_id, user_id) SELECT ` + w0 + `, id, ` + pid("u3") + ` FROM i`,
	"issue_labels":     newIssueCTE("i") + `INSERT INTO public.issue_labels (workspace_id, issue_id, label_id) SELECT ` + w0 + `, id, ` + pid("l1") + ` FROM i`,
	"issue_components": newIssueCTE("i") + `INSERT INTO public.issue_components (workspace_id, issue_id, component_id) SELECT ` + w0 + `, id, ` + pid("c1") + ` FROM i`,
	"issue_relations": newIssueCTE("a") + `, b AS (INSERT INTO public.issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("t1") + `, ` + newNum + `, ` + pid("it1") + `, 'p', ` + pid("st1") + `, 'backlog', 'z') RETURNING id) ` +
		`INSERT INTO public.issue_relations (id, workspace_id, issue_id, related_issue_id, type, created_by_type) SELECT gen_random_uuid(), ` + w0 + `, a.id, b.id, 'blocks', 'user' FROM a, b`,
	"issue_subscribers":   newIssueCTE("i") + `INSERT INTO public.issue_subscribers (workspace_id, issue_id, user_id) SELECT ` + w0 + `, id, ` + user1 + `::uuid` + ` FROM i`,
	"checklist_items":     `INSERT INTO public.checklist_items (id, workspace_id, issue_id, text, sort_key) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("is1") + `, 'p', 'a')`,
	"files":               `INSERT INTO public.files (id, workspace_id, storage_key, filename, mime_type, size_bytes, uploaded_by_type) VALUES (gen_random_uuid(), ` + w0 + `, 'ws/' || ` + rnd + `, 'a', 'text/plain', 1, 'user')`,
	"comments":            `INSERT INTO public.comments (id, workspace_id, issue_id, visibility, body_json, body_text) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("is1") + `, 'internal', '{}', 'p')`,
	"attachments":         `INSERT INTO public.attachments (id, workspace_id, issue_id, kind, url) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("is1") + `, 'link', 'https://example.test')`,
	"reactions":           `INSERT INTO public.reactions (id, workspace_id, issue_id, target_type, target_id, user_id, emoji) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("is1") + `, 'issue', ` + pid("is1") + `, ` + user1 + `::uuid` + `, substr(` + rnd + `, 1, 10))`,
	"mentions":            `INSERT INTO public.mentions (workspace_id, entity_type, entity_id, issue_id, user_id, visibility) VALUES (` + w0 + `, 'comment', gen_random_uuid(), ` + pid("is1") + `, ` + user1 + `::uuid` + `, 'internal')`,
	"worklogs":            `INSERT INTO public.worklogs (id, workspace_id, issue_id, user_id, started_on, seconds) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("is1") + `, ` + user1 + `::uuid` + `, current_date, 60)`,
	"issue_events":        `INSERT INTO public.issue_events (id, workspace_id, issue_id, type, actor_type, change_group_id, sync_id) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("is1") + `, 'issue.updated', 'system', gen_random_uuid(), 1)`,
	"issue_text_versions": `INSERT INTO public.issue_text_versions (id, workspace_id, issue_id, field, seq, reason) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("is1") + `, 'description', (floor(random() * 1000000000))::int, 'edit')`,
	"issue_undo_entries":  `INSERT INTO public.issue_undo_entries (id, workspace_id, change_group_id, issue_id, actor_id, op, before) VALUES (gen_random_uuid(), ` + w0 + `, gen_random_uuid(), ` + pid("is1") + `, ` + user1 + `::uuid` + `, 'status', '{}')`,
	"issue_drafts":        `INSERT INTO public.issue_drafts (id, workspace_id, user_id, instance_id, payload) VALUES (gen_random_uuid(), ` + w0 + `, ` + user1 + `::uuid` + `, gen_random_uuid(), '{}')`,
	"issue_templates":     `INSERT INTO public.issue_templates (id, workspace_id, name, payload, sort_key) VALUES (gen_random_uuid(), ` + w0 + `, ` + rnd + `, '{}', 'a')`,
	"issue_merges": newIssueCTE("a") + `, b AS (INSERT INTO public.issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("t1") + `, ` + newNum + `, ` + pid("it1") + `, 'p', ` + pid("st1") + `, 'backlog', 'z') RETURNING id) ` +
		`INSERT INTO public.issue_merges (id, workspace_id, source_issue_id, target_issue_id, change_group_id, moved, merged_by_id, undo_until) SELECT gen_random_uuid(), ` + w0 + `, a.id, b.id, gen_random_uuid(), '{}', ` + user1 + `::uuid` + `, now() + interval '1 day' FROM a, b`,
	"external_refs": `INSERT INTO public.external_refs (id, workspace_id, entity_type, entity_id, source, external_id) VALUES (gen_random_uuid(), ` + w0 + `, 'issue', ` + pid("is1") + `, 'linear', ` + rnd + `)`,
}
