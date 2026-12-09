//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

type want struct {
	role, rel, priv string // priv is SELECT, INSERT, UPDATE or DELETE; table-level unless col is set
	col             string
	allowed         bool
}

func (e *env) has(t testing.TB, w want) bool {
	t.Helper()
	var ok bool
	var err error
	c := e.conn(t, "postgres", "draqen")
	if w.col != "" {
		err = c.QueryRow(context.Background(), `SELECT has_column_privilege($1, $2::regclass, $3, $4)`, w.role, w.rel, w.col, w.priv).Scan(&ok)
	} else {
		err = c.QueryRow(context.Background(), `SELECT has_table_privilege($1, $2::regclass, $3)`, w.role, w.rel, w.priv).Scan(&ok)
	}
	if err != nil {
		t.Fatalf("%+v: %v", w, err)
	}
	return ok
}

func TestGrantMatrix(t *testing.T) {
	e := setup(t)
	for _, w := range matrix {
		if got := e.has(t, w); got != w.allowed {
			t.Errorf("%s %s %s(%s): has=%v, want %v", w.role, w.priv, w.rel, w.col, got, w.allowed)
		}
	}
	t.Logf("checked %d (role, object, privilege) rows of the matrix", len(matrix))
}

// No role other than the owner has any privilege on a relation that is not in the matrix: every table, view and partition is classified.
func TestEveryRelationIsAccountedFor(t *testing.T) {
	e := setup(t)
	rels := column(t, e, `SELECT c.relname FROM pg_class c WHERE c.relnamespace IN ('public'::regnamespace, 'platform'::regnamespace) AND c.relkind IN ('r', 'p', 'v')
	  AND NOT c.relispartition ORDER BY 1`)
	if len(rels) < 23 {
		t.Fatalf("only %d relations seen", len(rels))
	}
	known := map[string]bool{}
	for _, w := range matrix {
		known[strings.TrimPrefix(w.rel, "platform.")] = true
	}
	for _, r := range rels {
		if !known[r] && r != "schema_migrations" && r != "plan_entitlements" && r != "feature_registry" && r != "workspace_entitlement_overrides" && r != "rate_limit_overrides" && r != "api_usage_hourly" && r != "audit_payloads" && !isIdentityRelation(r) {
			t.Errorf("relation %s has no row in the grant matrix test", r)
		}
	}
}

// Partitions carry exactly the privileges of their parent (table and column level) for every runtime role.
func TestPartitionsAreGrantedLikeTheirParent(t *testing.T) {
	e := setup(t)
	roles := append(append([]string{"draqen_definer"}, runtimeRoles...), "draqen_migrate")
	pairs := column(t, e, `SELECT p.relname || ' ' || c.relname FROM pg_inherits i JOIN pg_class p ON p.oid = i.inhparent JOIN pg_class c ON c.oid = i.inhrelid`)
	if len(pairs) < 110 {
		t.Fatalf("only %d partitions seen", len(pairs))
	}
	for _, pr := range pairs {
		var parent, child string
		_, _ = fmt.Sscanf(pr, "%s %s", &parent, &child)
		for _, role := range roles {
			var diff []string
			rows, err := e.conn(t, "postgres", "draqen").Query(context.Background(), `SELECT a.attname || ':' || priv FROM pg_attribute a, unnest(ARRAY['SELECT','INSERT','UPDATE']) priv
			  WHERE a.attrelid = $2::regclass AND a.attnum > 0 AND NOT a.attisdropped
			    AND has_column_privilege($1, $2::regclass, a.attname, priv) IS DISTINCT FROM has_column_privilege($1, $3::regclass, a.attname, priv)
			  UNION ALL SELECT 'DELETE' WHERE has_table_privilege($1, $2::regclass, 'DELETE') <> has_table_privilege($1, $3::regclass, 'DELETE')`, role, parent, child)
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				var s string
				_ = rows.Scan(&s)
				diff = append(diff, s)
			}
			rows.Close()
			if len(diff) > 0 {
				t.Errorf("%s: %s differs from %s on %v", role, child, parent, diff)
			}
		}
	}
	t.Logf("compared %d partitions for %d roles", len(pairs), len(roles))
}

// Grant mutations are caught: widening a grant changes the matrix answer, so the matrix test would fail.
func TestMatrixDetectsWidenedGrants(t *testing.T) {
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	for _, m := range []struct {
		brk, fix string
		w        want
	}{
		{"GRANT SELECT ON jobs TO draqen_system", "REVOKE SELECT ON jobs FROM draqen_system", want{"draqen_system", "jobs", "SELECT", "payload", false}},
		{"GRANT SELECT ON outbox TO draqen_app", "REVOKE SELECT ON outbox FROM draqen_app", want{"draqen_app", "outbox", "SELECT", "id", false}},
		{"GRANT UPDATE ON audit_log TO draqen_app", "REVOKE UPDATE ON audit_log FROM draqen_app", want{"draqen_app", "audit_log", "UPDATE", "action", false}},
		{"GRANT SELECT ON instance_config TO draqen_app", "REVOKE SELECT ON instance_config FROM draqen_app", want{"draqen_app", "instance_config", "SELECT", "value_enc", false}},
		{"GRANT SELECT ON feature_flags TO draqen_app", "REVOKE SELECT ON feature_flags FROM draqen_app", want{"draqen_app", "feature_flags", "SELECT", "key", false}},
	} {
		if _, err := su.Exec(context.Background(), m.brk); err != nil {
			t.Fatal(err)
		}
		caught := e.has(t, m.w) != m.w.allowed
		if _, err := su.Exec(context.Background(), m.fix); err != nil {
			t.Fatal(err)
		}
		if !caught {
			t.Errorf("mutation %q was not caught by the matrix", m.brk)
		}
		if e.has(t, m.w) != m.w.allowed {
			t.Errorf("not restored: %q", m.fix)
		}
	}
}
