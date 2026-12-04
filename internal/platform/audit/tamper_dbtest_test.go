//go:build dbtest

package audit_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// chain returns a workspace with n sealed rows written one per transaction (distinct created_at).
func chain(t *testing.T, e *env, n int) uuid.UUID {
	t.Helper()
	ws := uuid.New()
	e.seed(t, ws, n, 1)
	if _, _, err := e.sealer(t, 0, clock.System()).SealWorkspace(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	return ws
}

// attack runs sql as the table owner with the user triggers off: an attacker with write access to the database and no knowledge of the chain.
func (e *env) attack(t testing.TB, sql string, args ...any) {
	t.Helper()
	ctx := context.Background()
	tx, err := e.admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `ALTER TABLE audit_log DISABLE TRIGGER USER`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `ALTER TABLE audit_log ENABLE TRIGGER USER`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func (e *env) attackAnchors(t testing.TB, sql string, args ...any) {
	t.Helper()
	ctx := context.Background()
	tx, err := e.admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	for _, q := range []string{`ALTER TABLE audit_anchors DISABLE TRIGGER USER`, sql, `ALTER TABLE audit_anchors ENABLE TRIGGER USER`} {
		if _, err := tx.Exec(ctx, q, argsFor(q, sql, args)...); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func argsFor(q, sql string, args []any) []any {
	if q == sql {
		return args
	}
	return nil
}

func expectBroken(t *testing.T, e *env, ws uuid.UUID, v audit.Verifier, seq int64, reason ...string) audit.Report {
	t.Helper()
	rep, err := v.VerifyDB(context.Background(), e.openDB(t), ws)
	if !errors.Is(err, audit.ErrChainBroken) || rep.OK() || rep.FirstBadSeq != seq {
		t.Fatalf("want a broken chain at %d, got err=%v report=%+v", seq, err, rep)
	}
	for _, r := range reason {
		if !strings.Contains(rep.Reason, r) {
			t.Fatalf("reason %q does not contain %q", rep.Reason, r)
		}
	}
	return rep
}

const at = ` WHERE workspace_id = $1 AND workspace_seq = `

// Every hash input, the hashes themselves, and the order are covered: a changed byte, a deleted row, a duplicated row or a reordered pair
// breaks the chain at the first affected sequence.
func TestTamperIsDetected(t *testing.T) {
	e := sharedEnv(t)
	flip := func(c string) string {
		return `UPDATE audit_log SET ` + c + ` = set_byte(` + c + `, 0, get_byte(` + c + `, 0) # 1)` + at
	}
	cases := []struct {
		name string
		sql  string
		bad  int64
	}{
		{"payload_hash byte", flip("payload_hash") + `4`, 4},
		{"row_hash byte", flip("row_hash") + `2`, 2},
		{"prev_hash byte", flip("prev_hash") + `5`, 5},
		{"action", `UPDATE audit_log SET action = 'x.y'` + at + `4`, 4},
		{"actor_type", `UPDATE audit_log SET actor_type = 'system'` + at + `4`, 4},
		{"actor_id", `UPDATE audit_log SET actor_id = gen_random_uuid()` + at + `4`, 4},
		{"on_behalf_of", `UPDATE audit_log SET on_behalf_of_user_id = gen_random_uuid()` + at + `4`, 4},
		{"level", `UPDATE audit_log SET level = 'security'` + at + `4`, 4},
		{"category", `UPDATE audit_log SET category = 'data'` + at + `4`, 4},
		{"target_type", `UPDATE audit_log SET target_type = 'other'` + at + `4`, 4},
		{"target_id", `UPDATE audit_log SET target_id = gen_random_uuid()` + at + `4`, 4},
		{"outcome", `UPDATE audit_log SET outcome = 'failure'` + at + `4`, 4},
		{"metadata", `UPDATE audit_log SET metadata = '{"v":1,"via":"x"}'` + at + `4`, 4},
		{"created_at one microsecond", `UPDATE audit_log SET created_at = created_at + interval '1 microsecond'` + at + `4`, 4},
		{"id", `UPDATE audit_log SET id = gen_random_uuid()` + at + `4`, 4},
		{"delete a middle row", `DELETE FROM audit_log` + at + `3`, 4},
		{"delete the first row", `DELETE FROM audit_log` + at + `1`, 2},
		{"swap two sequence numbers", `UPDATE audit_log SET workspace_seq = 5 - workspace_seq WHERE workspace_id = $1 AND workspace_seq IN (2, 3)`, 2},
		{"swap all chain columns of two rows", `UPDATE audit_log a SET workspace_seq = b.s, prev_hash = b.p, row_hash = b.r, sealed_at = b.t FROM
			(SELECT id, 5 - workspace_seq s, prev_hash p, row_hash r, sealed_at t FROM audit_log WHERE workspace_id = $1 AND workspace_seq IN (2, 3)) b WHERE a.id = b.id`, 2},
		{"swap created_at of two rows", `UPDATE audit_log a SET created_at = b.c FROM (SELECT id, first_value(created_at) OVER (ORDER BY workspace_seq DESC) c FROM audit_log
			WHERE workspace_id = $1 AND workspace_seq IN (2, 3)) b WHERE a.id = b.id AND a.workspace_seq = 2`, 2},
		{"duplicate a row", `INSERT INTO audit_log SELECT gen_random_uuid(), created_at, workspace_id, workspace_seq, prev_hash, row_hash, payload_hash, sealed_at, actor_type, actor_id,
			on_behalf_of_user_id, session_id, elevation_id, action, level, category, target_type, target_id, outcome, request_id, metadata FROM audit_log` + at + `3`, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ws := chain(t, e, 6)
			verifyOK(t, e, ws, audit.Verifier{CheckHead: true})
			e.attack(t, tc.sql, ws)
			var why []string
			if tc.name == "delete a middle row" {
				why = append(why, "deleted, duplicated or reordered") // the sequence check, not only the hashes, names it
			}
			expectBroken(t, e, ws, audit.Verifier{CheckHead: true}, tc.bad, why...)
		})
	}
}

// A row that claims to be sealed without a sequence is a defect, not a gap.
func TestHalfSealedRowIsDetected(t *testing.T) {
	e := sharedEnv(t)
	ws := chain(t, e, 3)
	e.seed(t, ws, 1, 1)
	e.attack(t, `UPDATE audit_log SET sealed_at = now() WHERE workspace_id = $1 AND workspace_seq IS NULL`, ws)
	expectBroken(t, e, ws, audit.Verifier{}, 0)
}

// Where the chain alone cannot see: rows removed at the tail leave a valid prefix. Only the head (CheckHead) or an anchor sees it; without
// either the verifier says OK, and StoreChecked/HeadChecked tell the caller how much was compared.
func TestTailDeletionNeedsHeadOrAnchor(t *testing.T) {
	e := sharedEnv(t)
	ws := chain(t, e, 6)
	e.attack(t, `DELETE FROM audit_log`+at+`6`, ws)
	rep := verifyOK(t, e, ws, audit.Verifier{})
	if rep.HeadChecked || rep.StoreChecked || rep.LastSeq != 5 {
		t.Fatalf("a bare verify must say what it did not compare: %+v", rep)
	}
	expectBroken(t, e, ws, audit.Verifier{CheckHead: true}, 6)
}
