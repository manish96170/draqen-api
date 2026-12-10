//go:build dbtest

package roles

import (
	_ "embed"
	"sort"
	"strings"
	"testing"
)

//go:embed testdata/issues_columns.tsv
var issuesColumns string

//go:embed testdata/issues_keys.tsv
var issuesKeys string

//go:embed testdata/issues_indexes.tsv
var issuesIndexes string

func issuesTables() []string {
	seen := map[string]bool{}
	for _, f := range parseTSV(issuesColumns, 6) {
		seen[f[0]] = true
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// issuesColumnProblems compares the columns of the 33 tables with the expectation in testdata (derived from the data model, never read back from the migration).
func issuesColumnProblems(t testing.TB, e *env) []string {
	want := map[string]bool{}
	for _, f := range parseTSV(issuesColumns, 6) {
		fl := f[5]
		if fl == "surrogate" {
			fl = ""
		}
		want[strings.Join([]string{f[0], f[1], f[2], f[3], f[4], fl}, "|")] = true
	}
	var out []string
	got := map[string]bool{}
	for _, l := range column(t, e, strings.Replace(columnsSQL, "c.relkind = 'r'", "c.relkind IN ('r', 'p')", 1), issuesTables()) {
		got[l] = true
		if !want[l] {
			out = append(out, "unexpected column: "+l)
		}
	}
	for l := range want {
		if !got[l] {
			out = append(out, "missing or different column: "+l)
		}
	}
	return out
}

// F04-U50: the 33 tables of domain 02 exist with the columns, types, nullability and defaults of the data model (without rich_text_file_refs of F05-U03).
func TestIssuesColumnsMatchTheDataModel(t *testing.T) {
	e := setup(t)
	for _, p := range issuesColumnProblems(t, e) {
		t.Error(p)
	}
	if n := len(issuesTables()); n != 33 {
		t.Errorf("%d tables in the expectation, want the 33 of the row", n)
	}
	if got := column(t, e, `SELECT relname FROM pg_class WHERE relnamespace = 'public'::regnamespace AND relname IN ('rich_text_file_refs', 'statuses', 'customers', 'import_jobs')`); len(got) != 0 {
		t.Errorf("tables of other units exist: %v", got)
	}
}

func TestIssuesGeneratedColumnsAndCollation(t *testing.T) {
	e := setup(t)
	for _, c := range []struct{ tbl, col, expr string }{
		{"issues", "priority_sort", "CASE priority WHEN 0 THEN 5 ELSE (priority)::integer END"},
		{"issues", "title_text", "lower(btrim(regexp_replace(title, '\\s+'::text, ' '::text, 'g'::text)))"},
		{"issue_support", "has_sla", "(sla_state <> 'none'::text)"},
		{"comments", "search", "to_tsvector('simple'::regconfig, \"left\"(body_text, 200000))"},
	} {
		got := column(t, e, `SELECT regexp_replace(pg_get_expr(d.adbin, d.adrelid), '\s+', ' ', 'g') FROM pg_attrdef d JOIN pg_attribute a ON a.attrelid = d.adrelid AND a.attnum = d.adnum WHERE d.adrelid = $1::regclass AND a.attname = $2`, c.tbl, c.col)
		if len(got) != 1 || strings.TrimSpace(strings.ReplaceAll(got[0], "( ", "(")) != strings.ReplaceAll(c.expr, "( ", "(") {
			t.Errorf("%s.%s: %v, want %q", c.tbl, c.col, got, c.expr)
		}
	}
	if got := column(t, e, `SELECT table_name || '.' || column_name FROM config.sort_key_collation_violations() WHERE table_name IN ('issues', 'checklist_items', 'issue_templates')`); len(got) != 0 {
		t.Errorf("sort_key columns without collation C: %v", got)
	}
}

func issuesActualKeys(t testing.TB, e *env) map[string]bool {
	got := map[string]bool{}
	for _, l := range column(t, e, strings.Replace(keysSQL, "ELSE 'other' END", "WHEN confdeltype = 'r' THEN 'restrict' ELSE 'other' END", 1), issuesTables()) {
		got[strings.ReplaceAll(l, "|", "\t")] = true
	}
	return got
}

// issuesKeyProblems: every key of the expectation exists, no foreign key exists that the data model and the unit do not name.
func issuesKeyProblems(t testing.TB, e *env) []string {
	got := issuesActualKeys(t, e)
	want := map[string]bool{}
	var out []string
	for _, f := range parseTSV(issuesKeys, 6) {
		k := strings.Join(f, "\t")
		want[k] = true
		if !got[k] {
			out = append(out, "missing key: "+strings.Join(f, " | "))
		}
	}
	for l := range got {
		if !want[l] {
			out = append(out, "key not in the model: "+l)
		}
	}
	return out
}

func TestIssuesKeysMatchTheDataModel(t *testing.T) {
	e := setup(t)
	for _, p := range issuesKeyProblems(t, e) {
		t.Error(p)
	}
}

func issuesIndexProblems(t testing.TB, e *env) []string {
	got := map[string]bool{}
	for _, l := range column(t, e, indexSQL, issuesTables()) {
		got[l] = true
	}
	var out []string
	for _, f := range parseTSV(issuesIndexes, 4) {
		if w := strings.Join(f, "|"); !got[w] {
			out = append(out, "missing index: "+w)
		}
	}
	return out
}

func TestIssuesIndexesMatchTheDataModel(t *testing.T) {
	e := setup(t)
	for _, p := range issuesIndexProblems(t, e) {
		t.Error(p)
	}
	if got := column(t, e, `SELECT count(*)::text FROM pg_index i JOIN pg_class c ON c.oid = i.indrelid WHERE c.relname = 'issues' AND NOT i.indisvalid`); got[0] != "0" {
		t.Errorf("invalid indexes on issues: %s", got[0])
	}
}

// F10-92 adds the foreign keys into projects, milestones and cycles (option (b) of the base migrations note). The foreign keys of the module's tables into the other later modules are NOT created here (the module of the parent adds each one), the foreign keys of config and identity into this module are.
func TestIssuesCrossDomainKeys(t *testing.T) {
	e := setup(t)
	want := []string{"team_issue_types|fk_team_issue_types_issue_type_id|issue_types", "team_issue_types|fk_team_issue_types_default_template_id|issue_templates", "field_configs|fk_field_configs_issue_type_id|issue_types",
		"effective_field_configs|fk_effective_field_configs_issue_type_id|issue_types", "field_change_backups|fk_field_change_backups_issue_id|issues", "branding|fk_branding_logo_file_id|files",
		"branding|fk_branding_logo_dark_file_id|files", "branding|fk_branding_favicon_file_id|files", "issue_shares|fk_issue_shares_issue_id|issues", "invitation_shares|fk_invitation_shares_issue_id|issues"}
	got := column(t, e, `SELECT conrelid::regclass::text || '|' || conname || '|' || confrelid::regclass::text FROM pg_constraint WHERE contype = 'f' AND confrelid::regclass::text IN ('issue_types', 'issue_templates', 'issues', 'files')
	  AND conrelid::regclass::text IN ('team_issue_types', 'field_configs', 'effective_field_configs', 'field_change_backups', 'branding', 'issue_shares', 'invitation_shares') AND convalidated`)
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("validated cross-domain keys:\n got  %v\n want %v", got, want)
	}
	if n := column(t, e, `SELECT count(*)::text FROM pg_constraint WHERE contype = 'f' AND conrelid::regclass::text = ANY($1) AND confrelid::regclass::text IN ('statuses', 'customers', 'customer_contacts', 'intake_sources', 'email_messages', 'import_jobs', 'sync_connectors')`, issuesTables()); n[0] != "0" {
		t.Errorf("%s foreign keys into later modules were created", n[0])
	}
}
