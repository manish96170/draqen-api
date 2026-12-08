//go:build dbtest

package audit_test

import (
	"context"
	"strings"
	"testing"
)

// Policies and functions: the exact set (a policy outside it fails), no new definer function, the trigger function is not definer and pins
// search_path, the role graph is still closed.
func TestPoliciesFunctionsAndRoleGraph(t *testing.T) {
	e := sharedEnv(t)
	rows, err := e.admin.Query(context.Background(), `SELECT tablename || '|' || policyname || '|' || cmd || '|' || array_to_string(roles, ',') || '|' || permissive FROM pg_policies WHERE tablename IN ('audit_chain_heads', 'audit_anchors') ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		got = append(got, s)
	}
	rows.Close()
	want := []string{
		"audit_anchors|system_anchor_insert|INSERT|draqen_system|PERMISSIVE", "audit_anchors|system_anchor_read|SELECT|draqen_system|PERMISSIVE",
		"audit_anchors|system_anchor_write|UPDATE|draqen_system|PERMISSIVE", "audit_anchors|ws_isolation|ALL|public|PERMISSIVE",
		"audit_chain_heads|system_head_insert|INSERT|draqen_system|PERMISSIVE", "audit_chain_heads|system_head_read|SELECT|draqen_system|PERMISSIVE",
		"audit_chain_heads|system_head_write|UPDATE|draqen_system|PERMISSIVE", "audit_chain_heads|ws_isolation|ALL|public|PERMISSIVE",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("policies\n got %v\nwant %v", got, want)
	}
	var forced int
	if err := e.admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_class WHERE relname IN ('audit_chain_heads', 'audit_anchors') AND relrowsecurity AND relforcerowsecurity`).Scan(&forced); err != nil || forced != 2 {
		t.Fatalf("ENABLE and FORCE RLS on %d of 2 tables: %v", forced, err)
	}
	var defs string
	if err := e.admin.QueryRow(context.Background(), `SELECT string_agg(p.proname || ':' || p.prosecdef::text, ',' ORDER BY p.proname) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'audit' AND p.prosecdef`).Scan(&defs); err != nil || defs != "write:true,write:true" { // the six-argument function and the payload overload (U69)
		t.Fatalf("definer functions of schema audit: %q %v", defs, err)
	}
	var cfg []string
	var pub bool
	if err := e.admin.QueryRow(context.Background(), `SELECT proconfig, has_function_privilege('public', p.oid, 'EXECUTE') FROM pg_proc p WHERE proname = 'guard_anchor'`).Scan(&cfg, &pub); err != nil || pub || len(cfg) != 1 || !strings.HasPrefix(cfg[0], "search_path=") {
		t.Fatalf("guard_anchor: %v %v %v", cfg, pub, err)
	}
	var rep string
	if err := e.admin.QueryRow(context.Background(), `SELECT ops.role_report(true)`).Scan(&rep); err != nil || rep != "" {
		t.Fatalf("role report: %q %v", rep, err)
	}
}
