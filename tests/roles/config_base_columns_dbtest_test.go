//go:build dbtest

package roles

import (
	"context"
	_ "embed"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

//go:embed testdata/config_columns.tsv
var configColumns string

func configTables() []string {
	seen := map[string]bool{}
	for _, f := range parseTSV(configColumns, 6) {
		seen[f[0]] = true
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// configColumnProblems compares the columns of the 25 tables with the expectation in testdata (derived from the data model, never read back from the migration).
func configColumnProblems(t testing.TB, e *env) []string {
	want := map[string]bool{}
	for _, f := range parseTSV(configColumns, 6) {
		fl := f[5]
		if fl == "surrogate" {
			fl = ""
		}
		want[strings.Join([]string{f[0], f[1], f[2], f[3], f[4], fl}, "|")] = true
	}
	var out []string
	got := map[string]bool{}
	for _, l := range column(t, e, columnsSQL, configTables()) {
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

// F03-37: every table of domain 03 that the unit owns exists with the columns, types, nullability and defaults of the data model.
func TestConfigColumnsMatchTheDataModel(t *testing.T) {
	e := setup(t)
	for _, p := range configColumnProblems(t, e) {
		t.Error(p)
	}
	if n := len(configTables()); n != 25 {
		t.Errorf("%d tables in the expectation, want the 25 of the row", n)
	}
}

// The level of a field layer is generated (3.11); workflows and statuses (F06-01) and the tables of F00 are not created by the unit.
func TestConfigGeneratedAndAbsent(t *testing.T) {
	e := setup(t)
	if got := column(t, e, `SELECT regexp_replace(pg_get_expr(d.adbin, d.adrelid), '\s+', ' ', 'g') FROM pg_attrdef d JOIN pg_attribute a ON a.attrelid = d.adrelid AND a.attnum = d.adnum WHERE d.adrelid = 'field_configs'::regclass AND a.attname = 'level'`); len(got) != 1 ||
		got[0] != "( CASE WHEN (team_id IS NOT NULL) THEN 1 ELSE 0 END + CASE WHEN (issue_type_id IS NOT NULL) THEN 2 ELSE 0 END)" {
		t.Errorf("level expression: %v", got)
	}
	if got := column(t, e, `SELECT relname FROM pg_class WHERE relnamespace = 'public'::regnamespace AND relname IN ('workflows', 'statuses', 'team_role_defaults', 'project_role_defaults')`); len(got) != 0 {
		t.Errorf("tables of other units exist: %v", got)
	}
}

// config.sort_key_collation_violations is the sort_key collation check of step 1: empty on the whole database, and it finds a column with the default collation.
func TestConfigSortKeyCollationCheck(t *testing.T) {
	e := setup(t)
	if got := column(t, e, `SELECT table_name || '.' || column_name FROM config.sort_key_collation_violations()`); len(got) != 0 {
		t.Errorf("sort_key columns without collation C: %v", got)
	}
	su := e.conn(t, "postgres", "draqen")
	if _, err := su.Exec(context.Background(), `CREATE TABLE zz_bad_sort (sort_key text)`); err != nil {
		t.Fatal(err)
	}
	if got := column(t, e, `SELECT table_name || '.' || column_name FROM config.sort_key_collation_violations()`); len(got) != 1 || got[0] != "public.zz_bad_sort.sort_key" {
		t.Errorf("mutation not caught: %v", got)
	}
}

func bg() context.Context { return context.Background() }

// pgxApp opens a new connection as the app role (each caller gets its own, for concurrent transactions).
func pgxApp(e *env, t testing.TB) (*pgx.Conn, error) {
	c, err := pgx.Connect(context.Background(), e.dsn("draqen_app", "draqen"))
	if err == nil {
		t.Cleanup(func() { _ = c.Close(context.Background()) })
	}
	return c, err
}
