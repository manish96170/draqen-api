//go:build dbtest

package audit_test

import (
	"context"
	"sort"
	"strings"
	"testing"
)

var hashInputs = []string{"id", "created_at", "workspace_id", "workspace_seq", "prev_hash", "row_hash", "sealed_at", "payload_hash", "actor_type", "actor_id",
	"on_behalf_of_user_id", "action", "level", "category", "target_type", "target_id", "outcome", "metadata"}

// cols lists the columns of rel on which role holds priv (a catalogue read, never a guess).
func (e *env) cols(t *testing.T, role, rel, priv string) string {
	t.Helper()
	rows, err := e.admin.Query(context.Background(), `SELECT a.attname FROM pg_attribute a WHERE a.attrelid = $2::regclass AND a.attnum > 0 AND NOT a.attisdropped
		AND has_column_privilege($1, a.attrelid, a.attnum, $3) ORDER BY a.attname`, role, rel, priv)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		_ = rows.Scan(&c)
		out = append(out, c)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

func sorted(s ...string) string { sort.Strings(s); return strings.Join(s, ",") }

// Every privilege this unit adds, read from the catalogue, for the parent and for every partition of audit_log (the grants of a parent must be
// on its children, and the system role has no right outside the hash inputs).
func TestGrantsMatchTheTable(t *testing.T) {
	e := sharedEnv(t)
	rels := []string{"audit_log"}
	rows, err := e.admin.Query(context.Background(), `SELECT inhrelid::regclass::text FROM pg_inherits WHERE inhparent = 'audit_log'::regclass`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var r string
		_ = rows.Scan(&r)
		rels = append(rels, r)
	}
	rows.Close()
	if len(rels) != 6 {
		t.Fatalf("expected the parent and 5 bootstrap partitions, got %v", rels)
	}
	for _, rel := range rels {
		if got := e.cols(t, "draqen_system", rel, "SELECT"); got != sorted(hashInputs...) {
			t.Errorf("%s: system SELECT columns %s", rel, got)
		}
		if got := e.cols(t, "draqen_system", rel, "UPDATE"); got != sorted("workspace_seq", "prev_hash", "row_hash", "sealed_at") {
			t.Errorf("%s: system UPDATE columns %s", rel, got)
		}
		if got := e.cols(t, "draqen_system", rel, "INSERT"); got != "" {
			t.Errorf("%s: system INSERT columns %s", rel, got)
		}
	}
	want := map[string][3]string{ // relation -> role -> SELECT, INSERT, UPDATE columns of the system role
		"audit_chain_heads": {"id,last_hash,last_seq,updated_at,workspace_id", "id,last_hash,last_seq,updated_at,workspace_id", "last_hash,last_seq,updated_at"},
		"audit_anchors": {"anchored_at,id,object_lock_until,prev_anchor_hash,root_hash,row_count,s3_bucket,s3_key,s3_version_id,seq_from,seq_to,status,workspace_id",
			"anchored_at,id,prev_anchor_hash,root_hash,row_count,s3_bucket,s3_key,seq_from,seq_to,status,workspace_id", "object_lock_until,s3_version_id,status"},
	}
	for rel, w := range want {
		for i, p := range []string{"SELECT", "INSERT", "UPDATE"} {
			if got := e.cols(t, "draqen_system", rel, p); got != w[i] {
				t.Errorf("%s: system %s columns\n got %s\nwant %s", rel, p, got, w[i])
			}
		}
	}
}

// No role holds DELETE, TRUNCATE, REFERENCES or TRIGGER on the new tables, the other roles hold nothing, a tenant cannot read the heads, PUBLIC holds nothing.
func TestNoOtherPrivilegesOnTheNewTables(t *testing.T) {
	e := sharedEnv(t)
	for _, role := range []string{"draqen_app", "draqen_worker", "draqen_definer", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_system"} {
		for _, rel := range []string{"audit_chain_heads", "audit_anchors"} {
			var del bool
			if err := e.admin.QueryRow(context.Background(), `SELECT has_table_privilege($1, $2, 'DELETE,TRUNCATE,REFERENCES,TRIGGER')`, role, rel).Scan(&del); err != nil || del {
				t.Errorf("%s has DELETE/TRUNCATE/REFERENCES/TRIGGER on %s", role, rel)
			}
		}
	}
	for _, role := range []string{"draqen_worker", "draqen_definer", "draqen_authn", "draqen_public", "draqen_reporting"} {
		for _, rel := range []string{"audit_chain_heads", "audit_anchors"} {
			if got := e.cols(t, role, rel, "SELECT") + e.cols(t, role, rel, "INSERT") + e.cols(t, role, rel, "UPDATE"); got != "" {
				t.Errorf("%s has column privileges on %s: %s", role, rel, got)
			}
		}
	}
	if got := e.cols(t, "draqen_app", "audit_chain_heads", "SELECT"); got != "" {
		t.Errorf("a tenant can read chain heads: %s", got)
	}
	var acl int
	if err := e.admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_class c, aclexplode(c.relacl) x WHERE c.relname IN ('audit_chain_heads', 'audit_anchors') AND x.grantee = 0`).Scan(&acl); err != nil || acl != 0 {
		t.Errorf("PUBLIC holds %d privileges", acl)
	}
}
