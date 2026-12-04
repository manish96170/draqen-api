//go:build dbtest

package audit_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func state(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func verifyOK(t *testing.T, e *env, ws uuid.UUID, v audit.Verifier) audit.Report {
	t.Helper()
	rep, err := v.VerifyDB(context.Background(), e.openDB(t), ws)
	if err != nil || !rep.OK() {
		t.Fatalf("verify: %v %+v", err, rep)
	}
	return rep
}

// Rows get seq 1..n in (created_at, id) order across several batches, with prev links, the first prev_hash NULL, sealed_at set; a second run
// seals nothing; rows written afterwards continue the chain.
func TestSealBatchesAndContinue(t *testing.T) {
	e := sharedEnv(t)
	ws := uuid.New()
	e.seed(t, ws, 7, 3)
	s := e.sealer(t, 3, clock.System())
	rows, batches, err := s.SealWorkspace(context.Background(), ws)
	if err != nil || rows != 7 || batches != 3 {
		t.Fatalf("sealed %d rows in %d batches: %v", rows, batches, err)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE workspace_id=$1 AND sealed_at IS NOT NULL AND workspace_seq BETWEEN 1 AND 7 AND row_hash IS NOT NULL`, ws); n != 7 {
		t.Fatalf("%d sealed", n)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE workspace_id=$1 AND (workspace_seq = 1) = (prev_hash IS NULL)`, ws); n != 7 {
		t.Fatalf("only seq 1 may have a NULL prev_hash: %d", n)
	}
	var ordered bool
	if err := e.admin.QueryRow(context.Background(), `SELECT bool_and((created_at, id) >= (lag_c, lag_i)) FROM (SELECT created_at, id, lag(created_at) OVER w AS lag_c, lag(id) OVER w AS lag_i FROM audit_log WHERE workspace_id=$1 WINDOW w AS (ORDER BY workspace_seq)) x WHERE lag_c IS NOT NULL`, ws).Scan(&ordered); err != nil || !ordered {
		t.Fatalf("sequence does not follow (created_at, id): %v %v", ordered, err)
	}
	if rows, _, err := s.SealWorkspace(context.Background(), ws); err != nil || rows != 0 {
		t.Fatalf("second run sealed %d: %v", rows, err)
	}
	if rep := verifyOK(t, e, ws, audit.Verifier{CheckHead: true}); rep.RowsChecked != 7 || !rep.HeadChecked {
		t.Fatalf("%+v", rep)
	}
	e.seed(t, ws, 2, 1)
	if rows, _, err := s.SealWorkspace(context.Background(), ws); err != nil || rows != 2 {
		t.Fatalf("continue: %d %v", rows, err)
	}
	if rep := verifyOK(t, e, ws, audit.Verifier{CheckHead: true}); rep.RowsChecked != 9 || rep.LastSeq != 9 {
		t.Fatalf("%+v", rep)
	}
}

// The hash is the spec formula computed outside the sealer: sha256(prev || canonical json) over the stored columns, genesis for seq 1.
func TestStoredHashesEqualTheFormula(t *testing.T) {
	e := sharedEnv(t)
	ws := uuid.New()
	e.seed(t, ws, 4, 2)
	if _, _, err := e.sealer(t, 0, clock.System()).SealWorkspace(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	rows, err := e.admin.Query(context.Background(), `SELECT id, created_at, workspace_id, payload_hash, actor_type, actor_id, on_behalf_of_user_id, action, level, category, target_type, target_id, outcome, metadata, workspace_seq, prev_hash, row_hash FROM audit_log WHERE workspace_id=$1 ORDER BY workspace_seq`, ws)
	if err != nil {
		t.Fatal(err)
	}
	prev, n := audit.Genesis(ws), 0
	for rows.Next() {
		var r audit.Row
		if err := rows.Scan(&r.ID, &r.CreatedAt, &r.WorkspaceID, &r.PayloadHash, &r.ActorType, &r.ActorID, &r.OnBehalfOfUserID, &r.Action, &r.Level, &r.Category, &r.TargetType, &r.TargetID, &r.Outcome, &r.Metadata, &r.Seq, &r.PrevHash, &r.RowHash); err != nil {
			t.Fatal(err)
		}
		want, err := r.Hash(prev, r.Seq)
		if err != nil || string(want) != string(r.RowHash) {
			t.Fatalf("seq %d: %x != %x (%v)", r.Seq, want, r.RowHash, err)
		}
		prev, n = r.RowHash, n+1
	}
	if rows.Err() != nil || n != 4 {
		t.Fatalf("%d rows %v", n, rows.Err())
	}
}

// A payload erased after sealing leaves the chain valid (DEC-3), and the sealer never reads audit_payloads: the system role has no privilege on it.
func TestVerifyPassesAfterPayloadErasure(t *testing.T) {
	e := sharedEnv(t)
	ws := uuid.New()
	e.seed(t, ws, 3, 3)
	if _, _, err := e.sealer(t, 0, clock.System()).SealWorkspace(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_payloads WHERE workspace_id = $1 AND erased_at IS NULL`, ws); n != 3 {
		t.Fatalf("%d payload rows to erase", n)
	}
	if _, err := e.admin.Exec(context.Background(), `UPDATE audit_payloads SET actor_label = NULL, target_label = NULL, ip = NULL, user_agent = NULL, erased_at = now() WHERE workspace_id = $1`, ws); err != nil {
		t.Fatal(err)
	}
	verifyOK(t, e, ws, audit.Verifier{CheckHead: true})
	var has bool
	if err := e.admin.QueryRow(context.Background(), `SELECT has_table_privilege('draqen_system', 'audit_payloads', 'SELECT,INSERT,UPDATE,DELETE') OR has_any_column_privilege('draqen_system', 'audit_payloads', 'SELECT,INSERT,UPDATE')`).Scan(&has); err != nil || has {
		t.Fatalf("the system role has a privilege on audit_payloads: %v %v", has, err)
	}
}

// The system role reads only the hash inputs of audit_log: the columns outside the formula and the payload table are refused (42501).
func TestSystemRoleReadsOnlyHashInputs(t *testing.T) {
	e := sharedEnv(t)
	c, err := pgx.Connect(context.Background(), e.sysDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(context.Background())
	for _, q := range []string{`SELECT session_id FROM audit_log`, `SELECT request_id FROM audit_log`, `SELECT elevation_id FROM audit_log`, `SELECT * FROM audit_log`, `SELECT 1 FROM audit_payloads`} {
		if _, err := c.Exec(context.Background(), q); state(err) != "42501" {
			t.Errorf("%s: %v", q, err)
		}
	}
}
