//go:build dbtest

package roles

import (
	_ "embed"
	"sort"
	"strings"
	"testing"
)

//go:embed testdata/identity_columns.tsv
var identityColumns string

// tsv returns the data lines of a testdata table (tab separated, # comments), each split into n fields.
func tsv(t testing.TB, src string, n int) [][]string {
	t.Helper()
	return parseTSV(src, n)
}

func parseTSV(src string, n int) [][]string {
	var out [][]string
	for _, l := range strings.Split(src, "\n") {
		if l == "" || l[0] == '#' {
			continue
		}
		f := strings.Split(l, "\t")
		for len(f) < n {
			f = append(f, "")
		}
		out = append(out, f)
	}
	return out
}

func identityTables(t testing.TB) []string {
	seen := map[string]bool{}
	for _, f := range tsv(t, identityColumns, 6) {
		seen[f[0]] = true
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

const columnsSQL = `SELECT c.relname || '|' || a.attname || '|' || format_type(a.atttypid, a.atttypmod) || '|' || CASE WHEN a.attnotnull THEN 'not null' ELSE 'null' END || '|' ||
  CASE WHEN a.attgenerated = 's' THEN '' ELSE coalesce(pg_get_expr(d.adbin, d.adrelid), '') END || '|' ||
  CASE WHEN a.attgenerated = 's' THEN 'generated' WHEN co.collname = 'C' THEN 'collate_c' ELSE '' END
FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
LEFT JOIN pg_attrdef d ON d.adrelid = c.oid AND d.adnum = a.attnum LEFT JOIN pg_collation co ON co.oid = a.attcollation
WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'r' AND c.relname = ANY($1) ORDER BY 1`

// F02-48: every table of domain 01 exists with exactly the columns, types, nullability and defaults of the data model (docs db/schema.json, with the two prose
// tables re-read from data-model 01 3.22): the expectation is the table in testdata, never read back from the migration.
func TestIdentityColumnsMatchTheDataModel(t *testing.T) {
	e := setup(t)
	want := map[string]bool{}
	for _, f := range tsv(t, identityColumns, 6) {
		fl := f[5]
		if fl == "surrogate" {
			fl = ""
		}
		want[strings.Join([]string{f[0], f[1], f[2], f[3], f[4], fl}, "|")] = true
	}
	got := map[string]bool{}
	for _, l := range column(t, e, columnsSQL, identityTables(t)) {
		got[l] = true
	}
	for l := range want {
		if !got[l] {
			t.Errorf("missing or different column: %s", l)
		}
	}
	for l := range got {
		if !want[l] {
			t.Errorf("unexpected column: %s", l)
		}
	}
	if n := len(identityTables(t)); n != 44 {
		t.Errorf("%d identity tables in the expectation, want 44 (43 of the row and api_key_teams)", n)
	}
}

// The generated seat column holds status = 'active' (4.1.1) and the two tables of F02-02 do not exist yet.
func TestIdentityGeneratedAndAbsent(t *testing.T) {
	e := setup(t)
	if got := column(t, e, `SELECT pg_get_expr(d.adbin, d.adrelid) FROM pg_attrdef d JOIN pg_attribute a ON a.attrelid = d.adrelid AND a.attnum = d.adnum WHERE d.adrelid = 'workspace_members'::regclass AND a.attname = 'counts_as_seat'`); len(got) != 1 || got[0] != "(status = 'active'::text)" {
		t.Errorf("counts_as_seat expression: %v", got)
	}
	if got := column(t, e, `SELECT relname FROM pg_class WHERE relnamespace = 'public'::regnamespace AND relname IN ('invitation_shares', 'access_review_items')`); len(got) != 0 {
		t.Errorf("tables of F02-02 exist: %v", got)
	}
}
