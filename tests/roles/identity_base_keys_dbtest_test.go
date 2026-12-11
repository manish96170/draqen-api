//go:build dbtest

package roles

import (
	_ "embed"
	"strings"
	"testing"
)

//go:embed testdata/identity_keys.tsv
var identityKeys string

const keysSQL = `WITH k AS (
  SELECT c.contype, c.conrelid::regclass::text AS tbl, c.confrelid::regclass::text AS reft, c.confdeltype,
    (SELECT string_agg(a.attname, ',' ORDER BY x.ord) FROM unnest(c.conkey) WITH ORDINALITY x(n, ord) JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = x.n) AS cols,
    (SELECT string_agg(a.attname, ',' ORDER BY x.ord) FROM unnest(c.confkey) WITH ORDINALITY x(n, ord) JOIN pg_attribute a ON a.attrelid = c.confrelid AND a.attnum = x.n) AS refcols
  FROM pg_constraint c WHERE c.contype IN ('p', 'u', 'f') AND c.conrelid = ANY (SELECT oid FROM pg_class WHERE relnamespace = 'public'::regnamespace AND relname = ANY($1)))
SELECT CASE contype WHEN 'p' THEN 'pk' WHEN 'u' THEN 'uq' ELSE 'fk' END || '|' || tbl || '|' || cols || '|' || CASE WHEN contype = 'f' THEN reft ELSE '' END || '|' || coalesce(refcols, '') || '|' ||
  CASE WHEN contype <> 'f' THEN '' WHEN confdeltype = 'a' THEN 'no action' WHEN confdeltype = 'c' THEN 'cascade' WHEN confdeltype = 'n' THEN 'set null' ELSE 'other' END FROM k`

func actualKeys(t testing.TB, e *env) map[string]bool {
	got := map[string]bool{}
	for _, l := range column(t, e, keysSQL, identityTables(t)) {
		got[strings.ReplaceAll(l, "|", "\t")] = true
	}
	return got
}

// F02-48: the primary keys, the plain unique keys and the foreign keys of the data model exist on the tables of the unit (the foreign keys into customers, workflows and
// issues belong to later modules and are not in the expectation). The expectation is testdata derived from the model, not read back from the migration.
func TestIdentityKeysMatchTheDataModel(t *testing.T) {
	e := setup(t)
	got := actualKeys(t, e)
	for _, f := range tsv(t, identityKeys, 6) {
		if !got[strings.Join(f, "\t")] {
			t.Errorf("missing key: %s", strings.Join(f, " | "))
		}
	}
}

// Every foreign key of the identity tables is either in the model, a workspace_id -> workspaces(id) root key, or one of the decisions listed in identityKeyExtras.
func TestIdentityHasNoUnexplainedForeignKey(t *testing.T) {
	e := setup(t)
	want := map[string]bool{}
	for _, f := range tsv(t, identityKeys, 6) {
		want[strings.Join(f, "\t")] = true
	}
	for _, x := range identityKeyExtras {
		want[strings.Join(strings.Split(x, "|"), "\t")] = true
	}
	for l := range actualKeys(t, e) {
		f := strings.Split(l, "\t")
		if f[0] != "fk" || want[l] || f[2] == "workspace_id" && f[3] == "workspaces" && f[4] == "id" {
			continue
		}
		t.Errorf("foreign key not in the model: %s", strings.Join(f, " | "))
	}
}

// Decisions of the unit where the generated schema is wrong or silent (each is an OPEN item of the PR).
var identityKeyExtras = []string{
	"fk|saml_realm_config|workspace_id,jit_default_role_id|roles|workspace_id,id|no action",
	"fk|team_key_aliases|workspace_id,team_id|teams|workspace_id,id|set null",
	"fk|invitation_teams|workspace_id,team_id|teams|workspace_id,id|cascade",
	"fk|issue_shares|workspace_id,customer_id|customers|workspace_id,id|no action",
	"fk|invitations|workspace_id,customer_id|customers|workspace_id,id|no action",
	"fk|view_as_sessions|workspace_id,target_customer_id|customers|workspace_id,id|no action",
	"fk|workspace_members|workspace_id,customer_id|customers|workspace_id,id|no action",
	"fk|groups|workspace_id,customer_id|customers|workspace_id,id|no action",
	"fk|domain_join_rules|workspace_id,customer_id|customers|workspace_id,id|no action",
}
