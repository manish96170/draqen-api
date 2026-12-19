//go:build dbtest

package roles

// F06-01: rows of the shared grant matrix (TestGrantMatrix, TestEveryRelationIsAccountedFor) for the four tables of module workflow: draqen_app reads, inserts and updates the
// listed columns, deletes the role defaults only (statuses and workflows are never hard deleted); no other role holds a privilege.
func init() {
	app := map[string][]string{
		"workflows":             {"name_default", "archived_at", "published_version"},
		"statuses":              {"name_default", "category", "deleted_at"},
		"team_role_defaults":    {"user_id", "sort_key"},
		"project_role_defaults": {"user_id", "sort_key"},
	}
	never := map[string][]string{
		"workflows":             {"id", "workspace_id", "created_at"},
		"statuses":              {"id", "workspace_id", "workflow_id", "created_at"},
		"team_role_defaults":    {"id", "team_id", "field_id"},
		"project_role_defaults": {"id", "project_id", "field_id"},
	}
	for t, cols := range app {
		matrix = append(matrix, want{role: "draqen_app", rel: t, priv: "SELECT", allowed: true}, want{role: "draqen_app", rel: t, priv: "INSERT", allowed: true},
			want{role: "draqen_app", rel: t, priv: "DELETE", allowed: t != "statuses" && t != "workflows"})
		for _, c := range cols {
			matrix = append(matrix, want{"draqen_app", t, "UPDATE", c, true})
		}
		for _, c := range never[t] {
			matrix = append(matrix, want{"draqen_app", t, "UPDATE", c, false})
		}
		for _, r := range []string{"draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_definer", "draqen_rollup", "draqen_instance"} {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
				matrix = append(matrix, want{role: r, rel: t, priv: priv})
			}
		}
	}
}
