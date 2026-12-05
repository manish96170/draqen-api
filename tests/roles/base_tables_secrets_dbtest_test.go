//go:build dbtest

package roles

import (
	"context"
	"testing"
)

const insSecretPair = `WITH ids AS (SELECT ` + idExpr + ` AS sid, ` + idExpr + ` AS vid), s AS (INSERT INTO managed_secrets (id, workspace_id, owner_domain, owner_ref, purpose, current_version_id) SELECT sid, $1, 'identity', $2, $3, vid FROM ids RETURNING id), v AS (INSERT INTO managed_secret_versions (id, workspace_id, secret_id, version_no, status, private_enc) SELECT vid, $1, sid, 1, 'active', '\x00' FROM ids RETURNING id) SELECT 1`

// A secret and its first version are written in one statement (the circular foreign key is deferred); metadata is readable, private material never.
func TestBaseTablesManagedSecrets(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	runSeq(t, e, wsA, []cfgTry{
		{"secret with its first version", insSecretPair, []any{wsA, "auth_realm:1", "saml_sp_signing"}, 1, ""},
		{"repeated owner and purpose", insSecretPair, []any{wsA, "auth_realm:1", "saml_sp_signing"}, 0, "23505"},
		{"same owner, other purpose", insSecretPair, []any{wsA, "auth_realm:1", "generic"}, 1, ""},
		{"unknown purpose", insSecretPair, []any{wsA, "auth_realm:2", "bogus"}, 0, "23514"},
		{"secret of another workspace", insSecretPair, []any{wsB, "auth_realm:3", "generic"}, 0, "42501"},
		{"metadata is readable", `SELECT count(public_cert_pem) FROM managed_secret_versions`, nil, 1, ""},
		{"private material is not readable", `SELECT private_enc FROM managed_secret_versions`, nil, 0, "42501"},
		{"wrapped key is not readable", `SELECT private_dek_wrapped FROM managed_secret_versions`, nil, 0, "42501"},
		{"key id is not readable", `SELECT 1 FROM managed_secret_versions WHERE private_kek_id IS NULL`, nil, 0, "42501"},
		{"private material can be destroyed", `UPDATE managed_secret_versions SET private_enc = NULL, private_dek_wrapped = NULL, status = 'retired', retired_at = now() WHERE status = 'active'`, nil, 2, ""},
		{"second active version of one secret", `INSERT INTO managed_secret_versions (id, workspace_id, secret_id, version_no, status) SELECT ` + idExpr + `, workspace_id, id, 2, 'active' FROM managed_secrets WHERE owner_ref = 'auth_realm:1' AND purpose = 'saml_sp_signing'`, nil, 1, ""},
		{"another active version of that secret", `INSERT INTO managed_secret_versions (id, workspace_id, secret_id, version_no, status) SELECT ` + idExpr + `, workspace_id, id, 3, 'active' FROM managed_secrets WHERE owner_ref = 'auth_realm:1' AND purpose = 'saml_sp_signing'`, nil, 0, "23505"},
		{"repeated version number", `INSERT INTO managed_secret_versions (id, workspace_id, secret_id, version_no, status) SELECT ` + idExpr + `, workspace_id, id, 2, 'next' FROM managed_secrets WHERE owner_ref = 'auth_realm:1' AND purpose = 'saml_sp_signing'`, nil, 0, "23505"},
		{"validity window reversed", `INSERT INTO managed_secret_versions (id, workspace_id, secret_id, version_no, status, not_before, not_after) SELECT ` + idExpr + `, workspace_id, id, 9, 'next', now(), now() - interval '1 day' FROM managed_secrets WHERE owner_ref = 'auth_realm:1' AND purpose = 'saml_sp_signing'`, nil, 0, "23514"},
		{"secret delete", `DELETE FROM managed_secrets`, nil, 0, "42501"},
	})
	su := e.conn(t, "postgres", "draqen")
	crossSecretPointers(t, e)
	// the foreign key to the versions is deferred: a secret whose current version does not exist fails at commit
	tx, err := su.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO managed_secrets (id, workspace_id, owner_domain, owner_ref, purpose, current_version_id) VALUES (`+idExpr+`, $1, 'x', 'y', 'generic', gen_random_uuid())`, wsA); err != nil {
		t.Fatalf("deferred check ran early: %v", err)
	}
	if st := sqlState(tx.Commit(ctx)); st != "23503" {
		t.Errorf("secret without a version: commit state %q, want 23503", st)
	}
	if _, err := su.Exec(ctx, `DELETE FROM managed_secrets WHERE workspace_id = $1`, wsA); err != nil {
		t.Fatalf("cascade delete of a secret: %v", err)
	}
	if n := scalarOf(e, t, `SELECT count(*)::text FROM managed_secret_versions`); n != "0" {
		t.Errorf("versions left after the secret was deleted: %s", n)
	}
}

// The current and next pointers of a secret reach only versions of that same secret (checked at commit: the pointers are deferred).
func crossSecretPointers(t *testing.T, e *env) {
	t.Helper()
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	for _, p := range []string{"saml_sp_signing", "generic"} {
		if _, err := su.Exec(ctx, insSecretPair, wsA, "auth_realm:1", p); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { _, _ = su.Exec(ctx, `DELETE FROM managed_secrets WHERE workspace_id = $1`, wsA) }()
	for _, col := range []string{"current_version_id", "next_version_id"} {
		tx, err := su.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, `UPDATE managed_secrets SET `+col+` = (SELECT v.id FROM managed_secret_versions v JOIN managed_secrets o ON o.id = v.secret_id WHERE o.owner_ref = 'auth_realm:1' AND o.purpose = 'generic' AND v.version_no = 1) WHERE owner_ref = 'auth_realm:1' AND purpose = 'saml_sp_signing'`)
		if err != nil {
			t.Fatalf("%s: deferred check ran early: %v", col, err)
		}
		if st := sqlState(tx.Commit(ctx)); st != "23503" {
			t.Errorf("%s at a version of another secret: commit state %q, want 23503", col, st)
		}
	}
	for _, col := range []string{"current_version_id", "next_version_id"} {
		if _, err := su.Exec(ctx, `UPDATE managed_secrets SET `+col+` = (SELECT id FROM managed_secret_versions WHERE secret_id = managed_secrets.id AND version_no = 1) WHERE owner_ref = 'auth_realm:1' AND purpose = 'saml_sp_signing'`); err != nil {
			t.Errorf("%s at a version of the same secret: %v", col, err)
		}
	}
}
