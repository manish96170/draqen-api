//go:build dbtest

package roles

import (
	"context"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

// F10-92 follow-up (kb/20261213120000, contract): the three original snapshot keys are gone, the cascade keys remain and are validated, a parent delete still purges the
// snapshot rows and draqen_app still cannot DELETE them. The contract file runs only with Options.Contract behind its gate, so the test releases 0.0.2 with min_compatible 0.0.2.
func TestKBSnapshotDuplicateKeysDropped(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	old := []string{"cycle_snapshots.fk_cycle_snapshots_cycle_id", "project_snapshots.fk_project_snapshots_project_id", "doc_snapshots.fk_doc_snapshots_document_id"}
	for _, k := range old {
		tb, c := splitKey(k)
		if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = $1::regclass AND conname = $2`, tb, c); len(n) != 1 {
			t.Fatalf("%s must exist before the contract file", k)
		}
	}
	runKBContract(t, e)

	for _, k := range old {
		tb, c := splitKey(k)
		if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = $1::regclass AND conname = $2`, tb, c); len(n) != 0 {
			t.Errorf("%s still exists", k)
		}
		if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = $1::regclass AND conname = $2 AND contype = 'f' AND convalidated AND confdeltype = 'c' AND NOT condeferrable`, tb, c+"_cascade"); len(n) != 1 {
			t.Errorf("%s_cascade is missing, not validated, not cascading or deferrable", k)
		}
	}
	for _, tb := range []string{"cycle_snapshots", "project_snapshots", "doc_snapshots"} {
		if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = $1::regclass AND contype = 'f' AND confrelid <> 'workspaces'::regclass`, tb); len(n) != 1 {
			t.Errorf("%s has %d parent foreign keys, want 1", tb, len(n))
		}
	}

	suLit(t, su, `INSERT INTO doc_snapshots (workspace_id, document_id, seq, state, state_vector) VALUES ($1, md5($1 || 'doc')::uuid, 1, '\x00'::bytea, '\x00'::bytea);
	  INSERT INTO cycle_snapshots (workspace_id, cycle_id, snapshot_date) VALUES ($1, md5($1 || 'cy1')::uuid, current_date);
	  INSERT INTO project_snapshots (workspace_id, project_id, snapshot_date) VALUES ($1, md5($1 || 'pa')::uuid, current_date)`, wsA)
	for _, tb := range []string{"cycle_snapshots", "project_snapshots", "doc_snapshots"} {
		tx, fin := issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
		_, err := tx.Exec(ctx, `DELETE FROM `+tb)
		fin()
		if sqlState(err) != "42501" {
			t.Errorf("draqen_app DELETE on %s: %v", tb, err)
		}
	}
	followupCascade(t, e)
}

func splitKey(k string) (string, string) {
	for i := range k {
		if k[i] == '.' {
			return k[:i], k[i+1:]
		}
	}
	return k, ""
}

func runKBContract(t *testing.T, e *env) {
	ctx := context.Background()
	if _, err := e.conn(t, "postgres", "draqen").Exec(ctx, `INSERT INTO platform.app_releases (release, git_sha, min_compatible_release) VALUES ('0.0.2', 'x', '0.0.2')`); err != nil {
		t.Fatal(err)
	}
	conn, err := migrate.Dial(ctx, e.dsn("draqen_migrate", "draqen"), 2*time.Minute, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	r, err := migrate.New(migrate.NewPgStore(conn, nil), e.migFS(), migrate.Options{Release: "0.0.2", Contract: true})
	if err != nil {
		t.Fatal(err)
	}
	done, err := r.Up(ctx)
	if err != nil {
		t.Fatalf("contract run: %v", err)
	}
	for _, d := range done {
		if d.Module == "kb" && d.Version == 20261213120000 && d.Phase == migrate.Contract {
			return
		}
	}
	t.Fatalf("the kb contract file did not run: %v", done)
}
