//go:build dbtest

package roles

import (
	"context"
	"testing"
)

// Future objects: nothing is granted by default (no default privileges), and a partition attached or created later is closed to every runtime role.
func TestFutureObjectsAreClosed(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	mig := e.conn(t, "draqen_migrate", "draqen")
	if n := column(t, e, `SELECT d.defaclobjtype::text FROM pg_default_acl d`); len(n) != 0 {
		t.Fatalf("default privileges exist: %v", n)
	}
	for _, s := range []string{
		`CREATE TABLE public.zz_future (id uuid, workspace_id uuid)`,
		`CREATE SEQUENCE public.zz_seq`,
		`CREATE FUNCTION public.zz_fn() RETURNS int LANGUAGE sql AS 'SELECT 1'`,
		`CREATE TABLE public.outbox_zz PARTITION OF public.outbox FOR VALUES FROM ('2031-01-01') TO ('2031-01-02')`,
		`CREATE TABLE public.consumer_inbox_zz PARTITION OF public.consumer_inbox FOR VALUES FROM ('2031-01-01') TO ('2031-01-02')`,
		`CREATE TABLE public.audit_log_zz PARTITION OF public.audit_log FOR VALUES FROM ('2031-01-01') TO ('2031-01-02')`,
		`CREATE VIEW public.zz_view AS SELECT 1 AS x`,
	} {
		if _, err := mig.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	su := e.conn(t, "postgres", "draqen")
	for _, role := range runtimeRoles {
		for _, rel := range []string{"zz_future", "outbox_zz", "consumer_inbox_zz", "audit_log_zz", "zz_view"} {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
				var ok bool
				if err := su.QueryRow(ctx, `SELECT has_table_privilege($1, $2::regclass, $3)`, role, "public."+rel, priv).Scan(&ok); err != nil || ok {
					t.Errorf("%s has %s on the new relation %s (%v)", role, priv, rel, err)
				}
			}
		}
		var seq bool
		if err := su.QueryRow(ctx, `SELECT has_sequence_privilege($1, 'public.zz_seq', 'USAGE') OR has_sequence_privilege($1, 'public.zz_seq', 'SELECT')`, role).Scan(&seq); err != nil || seq {
			t.Errorf("%s reaches a new sequence (%v)", role, err)
		}
	}
	// the one default PostgreSQL gives: EXECUTE for PUBLIC on a new function. The roles are the case, and the lint's function grant block is the guard.
	var pub bool
	if err := su.QueryRow(ctx, `SELECT has_function_privilege('draqen_app', 'public.zz_fn()', 'EXECUTE')`).Scan(&pub); err != nil {
		t.Fatal(err)
	}
	if !pub {
		t.Log("a new function is closed to the app")
	} else {
		t.Log("a new function carries PostgreSQL's PUBLIC EXECUTE until its migration revokes it: migrationlint requires that REVOKE (grant-block rule)")
	}
	// row security is forced on a new partition only when its migration says so: the existing partitions all are
	if bad := column(t, e, `SELECT c.relname FROM pg_class c WHERE c.relispartition AND c.relkind IN ('r', 'p') AND c.relnamespace = 'public'::regnamespace AND NOT (c.relrowsecurity AND c.relforcerowsecurity)
	  AND c.relname NOT IN ('outbox_zz', 'consumer_inbox_zz', 'audit_log_zz')`); len(bad) > 0 {
		t.Errorf("partitions without FORCE RLS: %v", bad)
	}
}
