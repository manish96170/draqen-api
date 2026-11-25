//go:build dbtest

package lockorder

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// ownerSQL creates STAND-IN lock holders for tables that other features own and that are not on main yet (config drafts and epochs, statuses,
// team counters, issues, comments, acl, roles and subject epochs). They carry real row locks, tenant FKs (issue to status and to team counter)
// and FORCE RLS, so the lock graph is real; workspace_sync, ops.next_sync_id and audit.write are the shipped objects. Approximations to replace
// when the owning migrations land: UUID ids, next_number bigint, workflows, team FK to teams, the counter and status guard triggers.
const ownerSQL = `
CREATE TABLE lo_config_drafts (workspace_id uuid NOT NULL, id int NOT NULL, rev int NOT NULL DEFAULT 0, PRIMARY KEY (workspace_id, id));
CREATE TABLE lo_config_epochs (workspace_id uuid PRIMARY KEY, epoch int NOT NULL DEFAULT 0);
CREATE TABLE lo_statuses (workspace_id uuid NOT NULL, id int NOT NULL, PRIMARY KEY (workspace_id, id));
CREATE TABLE lo_team_counters (workspace_id uuid NOT NULL, team_id int NOT NULL, n int NOT NULL DEFAULT 0, PRIMARY KEY (workspace_id, team_id));
CREATE TABLE lo_issues (workspace_id uuid NOT NULL, id bigint NOT NULL, team_id int NOT NULL, status_id int NOT NULL, PRIMARY KEY (workspace_id, id),
  FOREIGN KEY (workspace_id, status_id) REFERENCES lo_statuses (workspace_id, id), FOREIGN KEY (workspace_id, team_id) REFERENCES lo_team_counters (workspace_id, team_id));
CREATE TABLE lo_comments (workspace_id uuid NOT NULL, id bigint NOT NULL, issue_id bigint NOT NULL, PRIMARY KEY (workspace_id, id));
CREATE TABLE lo_acl (workspace_id uuid NOT NULL, id bigint NOT NULL, PRIMARY KEY (workspace_id, id));
CREATE TABLE lo_roles_epoch (workspace_id uuid PRIMARY KEY, epoch int NOT NULL DEFAULT 0);
CREATE TABLE lo_subject_epochs (workspace_id uuid NOT NULL, subject_id int NOT NULL, epoch int NOT NULL DEFAULT 0, PRIMARY KEY (workspace_id, subject_id));
CREATE FUNCTION lo_probe_sync(nowait boolean) RETURNS SETOF int LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public AS $f$
BEGIN
  IF nowait THEN
    RETURN QUERY SELECT 1 FROM workspace_sync WHERE workspace_id = current_setting('app.workspace_id')::uuid FOR UPDATE NOWAIT;
  ELSE
    RETURN QUERY SELECT 1 FROM workspace_sync WHERE workspace_id = current_setting('app.workspace_id')::uuid FOR UPDATE;
  END IF;
END $f$;
GRANT EXECUTE ON FUNCTION lo_probe_sync(boolean) TO draqen_app;
CREATE TABLE lo_history (workspace_id uuid NOT NULL, sync_id bigint NOT NULL, kind text NOT NULL);
DO $$ DECLARE t text; BEGIN
  FOR t IN SELECT unnest(ARRAY['lo_config_drafts','lo_config_epochs','lo_statuses','lo_team_counters','lo_issues','lo_comments','lo_acl','lo_roles_epoch','lo_subject_epochs','lo_history']) LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY ws ON %I USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid)$p$, t);
  END LOOP;
END $$;`

var seedStmts = []string{
	"INSERT INTO lo_config_drafts (workspace_id, id) VALUES ($1::uuid, 1)",
	"INSERT INTO lo_config_epochs (workspace_id) VALUES ($1::uuid)",
	"INSERT INTO lo_roles_epoch (workspace_id) VALUES ($1::uuid)",
	"INSERT INTO lo_subject_epochs (workspace_id, subject_id) VALUES ($1::uuid, 1)",
	"INSERT INTO lo_statuses (workspace_id, id) SELECT $1::uuid, g FROM generate_series(1, 3) g",
	"INSERT INTO lo_team_counters (workspace_id, team_id) SELECT $1::uuid, g FROM generate_series(1, 3) g",
	"INSERT INTO lo_issues (workspace_id, id, team_id, status_id) SELECT $1::uuid, g, 1 + g % 3, 1 FROM generate_series(1, 9) g",
}

// interimGrants stand in for the U58 roles migration until it merges; they are applied only when the shipped grants are absent.
const interimGrants = `
GRANT EXECUTE ON FUNCTION ops.next_sync_id(int) TO draqen_app;
GRANT EXECUTE ON FUNCTION audit.write(text, text, text, text, uuid, jsonb) TO draqen_app;`

func newFixture(t *testing.T) *testkit.TestDB {
	t.Helper()
	d := testkit.NewDBWith(t, testkit.Options{OwnerSQL: ownerSQL})
	if !shippedGrants(context.Background(), d.Pool()) {
		t.Log("INTERIM: the shipped grants (F00-U58) are absent, the fixture grants EXECUTE itself")
		d.OwnerExec(t, interimGrants)
	}
	return d
}

func shippedGrants(ctx context.Context, pool *pgxpool.Pool) bool {
	var ok bool
	q := "SELECT has_function_privilege('draqen_app', 'ops.next_sync_id(int)', 'EXECUTE') AND has_function_privilege('draqen_app', 'audit.write(text,text,text,text,uuid,jsonb)', 'EXECUTE')"
	return pool.QueryRow(ctx, q).Scan(&ok) == nil && ok
}

// seed runs as draqen_app inside a transaction carrying the workspace GUC, like production writes.
func seed(ctx context.Context, t *testing.T, pool *pgxpool.Pool, ws string) {
	t.Helper()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT set_config('app.workspace_id', $1, true)", ws); err != nil {
		t.Fatal(err)
	}
	for _, q := range seedStmts {
		if _, err := tx.Exec(ctx, q, ws); err != nil {
			t.Fatalf("seed failed: %v", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}
