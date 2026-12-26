//go:build dbtest

package filter_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

const semSeed = `
SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES
  ('00000000-0000-4000-8000-000000000001', 'human', 'ann-:WS:@example.test', 'Ann', now()),
  ('00000000-0000-4000-8000-000000000002', 'human', 'bo-:WS:@example.test', 'Bo', now()),
  ('00000000-0000-4000-8000-000000000003', 'human', 'cy-:WS:@example.test', 'Cy', now());
INSERT INTO workspaces (id, slug, name, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key, is_protected) VALUES (md5(':WS:r')::uuid, ':WS:', 'developer', 'Dev', 'internal', 'a', false);
INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id, status, joined_at) VALUES
  (md5(':WS:m1')::uuid, ':WS:', '00000000-0000-4000-8000-000000000001', 'internal', md5(':WS:r')::uuid, 'active', now()),
  (md5(':WS:m2')::uuid, ':WS:', '00000000-0000-4000-8000-000000000002', 'internal', md5(':WS:r')::uuid, 'active', now()),
  (md5(':WS:m3')::uuid, ':WS:', '00000000-0000-4000-8000-000000000003', 'internal', md5(':WS:r')::uuid, 'active', now());
INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES ('00000000-0000-4000-8000-000000000201', ':WS:', 'AAA', 'A', 'a'), ('00000000-0000-4000-8000-000000000202', ':WS:', 'BBB', 'B', 'b');
INSERT INTO projects (id, workspace_id, name, slug, status_id, sort_key) VALUES ('00000000-0000-4000-8000-000000000301', ':WS:', 'Px', 'px-project', gen_random_uuid(), 'a');
INSERT INTO labels (id, workspace_id, name) VALUES ('00000000-0000-4000-8000-000000000101', ':WS:', 'bug'), ('00000000-0000-4000-8000-000000000102', ':WS:', 'Feature');
INSERT INTO issue_types (id, workspace_id, key, name, plural_name) VALUES (md5(':WS:it')::uuid, ':WS:', 'bug', '{"en": "Bug"}', '{"en": "Bugs"}');
INSERT INTO workflows (id, workspace_id, name_i18n, name_default, seed_key) VALUES (md5(':WS:wf')::uuid, ':WS:', '{"en": "Software"}', 'Software', 'software');
INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id) VALUES (':WS:', '00000000-0000-4000-8000-000000000201', md5(':WS:it')::uuid, md5(':WS:wf')::uuid), (':WS:', '00000000-0000-4000-8000-000000000202', md5(':WS:it')::uuid, md5(':WS:wf')::uuid);
INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, is_default, sort_key) VALUES
  (md5(':WS:backlog')::uuid, ':WS:', md5(':WS:wf')::uuid, '{"en": "B"}', 'Backlog', 'backlog', true, 'a'),
  (md5(':WS:started')::uuid, ':WS:', md5(':WS:wf')::uuid, '{"en": "S"}', 'Started', 'started', false, 'b'),
  (md5(':WS:completed')::uuid, ':WS:', md5(':WS:wf')::uuid, '{"en": "C"}', 'Done', 'completed', false, 'c'),
  (md5(':WS:canceled')::uuid, ':WS:', md5(':WS:wf')::uuid, '{"en": "X"}', 'Canceled', 'canceled', false, 'd');
`

func seedSem(t *testing.T, tdb *testkit.TestDB, ws uuid.UUID, ds semDS) {
	t.Helper()
	tdb.OwnerExec(t, strings.ReplaceAll(captureSeed(ds), ":WS:", ws.String()))
}

func captureSeed(ds semDS) string {
	var sb strings.Builder
	sb.WriteString(semSeed)
	for n, row := range ds.Issues {
		id, typ := semUID(row["id"].(string)), row["state"].(map[string]any)["type"].(string)
		est, due, proj, ch := "NULL", "NULL", "NULL", "NULL"
		if v, ok := row["estimate"].(float64); ok {
			est = ftoa(v)
		}
		if v, ok := row["due_date"].(string); ok {
			due = "'" + v + "'"
		}
		if p, ok := row["project"].(map[string]any); ok {
			proj = "'" + p["id"].(string) + "'"
		}
		if v, ok := row["channel"].(string); ok {
			ch = "'" + v + "'"
		}
		sla := "'none'"
		if row["has_sla"] == true {
			sla = "'ok'"
		}
		sb.WriteString("INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, priority, estimate_points, due_date, project_id, channel, created_at) VALUES ('" +
			id.String() + "', ':WS:', '" + row["team"].(map[string]any)["id"].(string) + "', " + ftoa(float64(n+1)) + ", md5(':WS:it')::uuid, " + quote(row["title"].(string)) +
			", md5(':WS:" + typ + "')::uuid, '" + typ + "', 'k" + ftoa(float64(n)) + "', " + ftoa(row["priority"].(float64)) + ", " + est + ", " + due + ", " + proj + ", " + ch + ", '" +
			row["created_at"].(string) + "');\nINSERT INTO issue_support (workspace_id, issue_id, team_id, sla_state) VALUES (':WS:', '" + id.String() + "', '" +
			row["team"].(map[string]any)["id"].(string) + "', " + sla + ");\n")
		for _, a := range row["assignee"].([]any) {
			sb.WriteString("INSERT INTO issue_assignees (workspace_id, issue_id, user_id) VALUES (':WS:', '" + id.String() + "', '" + a.(map[string]any)["id"].(string) + "');\n")
		}
		for _, l := range row["labels"].([]any) {
			sb.WriteString("INSERT INTO issue_labels (workspace_id, issue_id, label_id) VALUES (':WS:', '" + id.String() + "', '" + l.(map[string]any)["id"].(string) + "');\n")
		}
	}
	return sb.String()
}

func ftoa(f float64) string { b, _ := json.Marshal(f); return string(b) }
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
