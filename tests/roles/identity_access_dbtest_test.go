//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
)

// F02-48: access tools, keys, OAuth, instance admins, organisations.
func TestIdentityAccessKeyAndInstanceRules(t *testing.T) {
	e := setup(t)
	e.seedIdentity(t)
	tx, done := suTx(e, t)
	defer done()
	ctx := context.Background()
	appUser, appKey := uuid.New(), uuid.New()
	for _, s := range []idStep{
		{`INSERT INTO users (id, kind, name, claimed_at) VALUES ($1, 'app', 'Bot', now())`, []any{appUser}},
		{`INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id) VALUES (gen_random_uuid(), $1, $2, 'internal', $3)`, []any{wsA, appUser, rDevA}},
		{`INSERT INTO app_users (id, workspace_id, user_id, name, created_by_id) VALUES ($1, $2, $3, 'Bot', $4)`, []any{uuid.New(), wsA, appUser, uOwnA}},
	} {
		if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
			t.Fatal(err)
		}
	}
	if n := countIn(t, tx, `SELECT count(*) FROM oauth_instance_clients WHERE client_id IN ('dqc_cli', 'dqc_mcp') AND is_public_client`); n != 2 {
		t.Errorf("first party clients seeded: %d", n)
	}
	org, realm := uuid.New(), uuid.New()
	for _, s := range []idStep{
		{`INSERT INTO organizations (id, slug, name) VALUES ($1, 'org-a', 'Org')`, []any{org}},
		{`INSERT INTO instance_auth_realms (id, name, provider, issuer, audience) VALUES ($1, 'r', 'oidc', 'i', 'a')`, []any{realm}},
	} {
		if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
			t.Fatal(err)
		}
	}
	const insReq = `INSERT INTO access_requests (id, workspace_id, requester_user_id, resource_type, reason) VALUES (gen_random_uuid(), $1, $2, 'team', 'need it')`
	const insEl = `INSERT INTO elevations (id, workspace_id, user_id, role_id, reason, expires_at, status, approved_by_id) VALUES (gen_random_uuid(), $1, $2, $3, 'r', now() + interval '1 hour', $4, $5)`
	const insShare = `INSERT INTO issue_shares (id, workspace_id, issue_id, user_id, customer_id, created_by_id) VALUES (gen_random_uuid(), $1, gen_random_uuid(), $2, $3, $4)`
	const insKey = `INSERT INTO api_keys (id, workspace_id, owner_user_id, kind, name, prefix, key_hash, created_by_id, session_id, expires_at) VALUES ($1, $2, $3, $4, 'k', 'p', gen_random_uuid()::text::bytea, $5, $6, $7)`
	const insGrant = `INSERT INTO oauth_grants (id, workspace_id, oauth_app_id, instance_client_id, actor, grantor_user_id, acting_user_id, scopes) VALUES (gen_random_uuid(), $1, $2, $3, 'user', $4, $4, '{read}')`
	expectStates(t, tx, []idCase{
		ic("an internal member files a request", "", insReq, wsA, uDevA),
		ic("a customer cannot file one", "23514", insReq, wsA, uCusA),
		ic("elevation of an internal member", "", insEl, wsA, uDevA, rOwnA, "pending", nil),
		ic("a customer cannot elevate", "23514", insEl, wsA, uCusA, rCusA, "pending", nil),
		ic("nobody approves their own elevation", "23514", insEl, wsA, uDevA, rOwnA, "active", uDevA),
		ic("active needs an approver", "23514", insEl, wsA, uDevA, rOwnA, "active", nil),
		ic("approved by another admin", "", insEl, wsA, uDevA, rOwnA, "active", uOwnA),
		ic("a share to a customer member", "", insShare, wsA, uCusA, nil, uOwnA),
		ic("a share to an internal member", "23514", insShare, wsA, uDevA, nil, uOwnA),
		ic("a share needs exactly one grantee", "23514", insShare, wsA, uCusA, uuid.New(), uOwnA),
		ic("a share without a grantee", "23514", insShare, wsA, nil, nil, uOwnA),
		ic("personal key", "", insKey, appKey, wsA, uOwnA, "personal", uOwnA, nil, nil),
		ic("workspace key of a human", "23514", insKey, appKey, wsA, uOwnA, "workspace", uOwnA, nil, nil),
		ic("workspace key of an app user", "", insKey, appKey, wsA, appUser, "workspace", uOwnA, nil, nil),
		ic("explorer key without a session", "23514", insKey, appKey, wsA, uOwnA, "explorer", uOwnA, nil, nil),
		ic("an app user row needs an app user", "23514", `INSERT INTO app_users (id, workspace_id, user_id, name, created_by_id) VALUES (gen_random_uuid(), $1, $2, 'x', $3)`, wsA, uDevA, uOwnA),
		ic("a grant needs an app or a client", "23514", insGrant, wsA, nil, nil, uOwnA),
		ic("a grant of a first party client", "", insGrant, wsA, nil, "dqc_cli", uOwnA),
		ic("a grant of an unknown client", "23503", insGrant, wsA, nil, "nope", uOwnA),
		ic("organisation links need cross company mode", "23514", `INSERT INTO workspace_organizations (workspace_id, organization_id) VALUES ($1, $2)`, wsA, org),
		ic("instance admin must be a human", "23514", `INSERT INTO instance_admins (user_id) VALUES ($1)`, appUser),
		ic("instance admin", "", `INSERT INTO instance_admins (user_id) VALUES ($1)`, uOwnA),
		ic("instance session of a non admin", "23514", `INSERT INTO instance_sessions (id, user_id, realm_id, session_key, auth_time, expires_at, absolute_expires_at) VALUES (gen_random_uuid(), $1, $2, 'k', now(), now(), now())`, uDevA, realm),
	})
}

// F02-48: the mirror column of instance admins and the last admin guard.
func TestIdentityInstanceAdminGuard(t *testing.T) {
	e := setup(t)
	e.seedIdentity(t)
	tx, done := suTx(e, t)
	defer done()
	ctx := context.Background()
	if _, err := tx.Exec(ctx, `INSERT INTO instance_admins (user_id) VALUES ($1)`, uOwnA); err != nil {
		t.Fatal(err)
	}
	if got := countIn(t, tx, `SELECT count(*) FROM users WHERE id = $1 AND is_instance_admin`, uOwnA); got != 1 {
		t.Errorf("the mirror column of the instance admin: %d", got)
	}
	if _, err := tx.Exec(ctx, `SET CONSTRAINTS ALL IMMEDIATE`); err != nil {
		t.Fatal(err)
	}
	expectStates(t, tx, []idCase{
		ic("the last instance admin stays", "23514", `UPDATE instance_admins SET revoked_at = now() WHERE user_id = $1`, uOwnA),
		ic("another admin first", "", `WITH n AS (INSERT INTO instance_admins (user_id) VALUES ($2)) UPDATE instance_admins SET revoked_at = now() WHERE user_id = $1`, uOwnA, uDevA),
	})
}

// The platform keys promised to the identity unit exist, are validated and reject unknown parents.
func TestIdentityPlatformForeignKeys(t *testing.T) {
	e := setup(t)
	e.seedIdentity(t)
	for _, c := range []string{"fk_config_epochs_workspace_id", "fk_voucher_redemptions_workspace_id", "fk_workspace_discounts_workspace_id", "fk_seat_snapshots_workspace_id",
		"fk_billing_events_workspace_id", "fk_subscriptions_workspace_id", "fk_invoices_workspace_id", "fk_retention_policies_workspace_id", "fk_retention_policies_team_id",
		"fk_retention_policies_updated_by_id", "fk_glossaries_team_id", "fk_vouchers_created_by_id", "fk_voucher_redemptions_redeemed_by_id", "fk_audit_verifications_requested_by_id"} {
		if got := scalarOf(e, t, `SELECT convalidated::text FROM pg_constraint WHERE conname = $1 AND contype = 'f'`, c); got != "true" {
			t.Errorf("%s: %s", c, got)
		}
	}
	tx, done := suTx(e, t)
	defer done()
	expectStates(t, tx, []idCase{
		ic("epoch row of an unknown workspace", "23503", `INSERT INTO config_epochs (workspace_id) VALUES (gen_random_uuid())`),
		ic("epoch row of a workspace", "", `INSERT INTO config_epochs (workspace_id) VALUES ($1)`, wsA),
	})
}

// Epoch bumps of the triggers: one raise per transaction and row, the roles row for role changes, the member row for membership changes.
func TestIdentityAuthzEpochTriggers(t *testing.T) {
	e := setup(t)
	e.seedIdentity(t)
	su := e.conn(t, "postgres", "draqen")
	ctx := context.Background()
	epoch := func(subject uuid.UUID) int {
		var n int
		if err := su.QueryRow(ctx, `SELECT authz_epoch FROM authz_epochs WHERE workspace_id = $1 AND subject_id = $2`, wsA, subject).Scan(&n); err != nil {
			t.Fatalf("epoch of %v: %v", subject, err)
		}
		return n
	}
	base := epoch(uuid.Nil)
	if epoch(uOwnA) != 1 {
		t.Fatalf("seed epoch of a member %d, want 1", epoch(uOwnA))
	}
	if _, err := su.Exec(ctx, `UPDATE roles SET name = 'Dev' WHERE id = $1`, rDevA); err != nil {
		t.Fatal(err)
	}
	if got := epoch(uuid.Nil); got != base+1 {
		t.Errorf("a role change raises the roles epoch: %d", got)
	}
	tx, _ := su.Begin(ctx)
	for i := 0; i < 3; i++ {
		if _, err := tx.Exec(ctx, `UPDATE roles SET name = 'Dev ' || $2::text WHERE id = $1`, rDevA, fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if got := epoch(uuid.Nil); got != base+2 {
		t.Errorf("three changes of one transaction raise the roles epoch once: %d", got)
	}
	if _, err := su.Exec(ctx, `UPDATE workspace_members SET status = 'suspended' WHERE user_id = $1`, uDevA); err != nil {
		t.Fatal(err)
	}
	if epoch(uDevA) != 2 || epoch(uOwnA) != 1 || epoch(uuid.Nil) != base+2 {
		t.Errorf("a status change raises only the member epoch: %d %d %d", epoch(uDevA), epoch(uOwnA), epoch(uuid.Nil))
	}
	if _, err := su.Exec(ctx, `UPDATE workspace_members SET title = 'x' WHERE user_id = $1`, uDevA); err != nil {
		t.Fatal(err)
	}
	if epoch(uDevA) != 2 {
		t.Errorf("a title change does not raise the epoch: %d", epoch(uDevA))
	}
}
