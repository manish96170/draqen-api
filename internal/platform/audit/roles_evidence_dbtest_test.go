//go:build dbtest

package audit_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (e *env) sysConn(t *testing.T) *pgx.Conn {
	t.Helper()
	c, err := pgx.Connect(context.Background(), e.sysDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}

// What the real roles can and cannot do to the evidence.
func TestRolesCannotRewriteEvidence(t *testing.T) {
	r := newRig(t)
	ws, _ := r.anchored(t, 3, 0)
	ctx := context.Background()
	sys := r.e.sysConn(t)
	for name, q := range map[string]string{
		"system edits a hash input":       fmt.Sprintf(`UPDATE audit_log SET action = 'x' WHERE workspace_id = '%s'`, ws),
		"system re-seals a sealed row":    fmt.Sprintf(`UPDATE audit_log SET row_hash = decode(repeat('00', 32), 'hex') WHERE workspace_id = '%s' AND workspace_seq = 2`, ws),
		"system deletes a row":            fmt.Sprintf(`DELETE FROM audit_log WHERE workspace_id = '%s'`, ws),
		"system inserts a row":            `INSERT INTO audit_log (id, workspace_id, payload_hash, actor_type, action, category) VALUES (gen_random_uuid(), gen_random_uuid(), 'x', 'system', 'a', 'config')`,
		"system edits an anchor root":     fmt.Sprintf(`UPDATE audit_anchors SET root_hash = decode(repeat('00', 32), 'hex') WHERE workspace_id = '%s'`, ws),
		"system reopens a written anchor": fmt.Sprintf(`UPDATE audit_anchors SET status = 'pending' WHERE workspace_id = '%s'`, ws),
		"system deletes an anchor":        fmt.Sprintf(`DELETE FROM audit_anchors WHERE workspace_id = '%s'`, ws),
		"system truncates anchors":        `TRUNCATE audit_anchors`,
		"system truncates the log":        `TRUNCATE audit_log`,
		"system selects a payload":        `SELECT count(*) FROM audit_payloads`,
		"system selects the request id":   `SELECT request_id FROM audit_log`,
	} {
		if _, err := sys.Exec(ctx, q); state(err) != "42501" {
			t.Errorf("%s: want 42501, got %v", name, err)
		}
	}
	app := func(q string) error {
		tx, err := r.e.app.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SELECT app.set_context($1, $2, 'internal', 'user')`, ws, uuid.New()); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, q)
		return err
	}
	for name, q := range map[string]string{
		"app updates the log": `UPDATE audit_log SET action = 'x'`, "app deletes from the log": `DELETE FROM audit_log`,
		"app inserts into the log": `INSERT INTO audit_log (id, workspace_id, payload_hash, actor_type, action, category) VALUES (gen_random_uuid(), gen_random_uuid(), 'x', 'user', 'a', 'config')`,
		"app reads the heads":      `SELECT * FROM audit_chain_heads`, "app writes an anchor": `UPDATE audit_anchors SET status = 'failed'`,
		"app deletes an anchor": `DELETE FROM audit_anchors`,
	} {
		if err := app(q); state(err) != "42501" {
			t.Errorf("%s: want 42501, got %v", name, err)
		}
	}
}
