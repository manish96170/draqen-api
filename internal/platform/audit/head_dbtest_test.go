//go:build dbtest

package audit_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// The sealer refuses to extend a chain that its head does not match: head rolled back, head deleted, last row removed.
func TestSealerRefusesAHeadThatDoesNotMatch(t *testing.T) {
	e := sharedEnv(t)
	for name, sql := range map[string]string{
		"head rolled back":                `UPDATE audit_chain_heads SET last_seq = last_seq - 1 WHERE workspace_id = $1`,
		"head deleted":                    `DELETE FROM audit_chain_heads WHERE workspace_id = $1`,
		"head hash edited":                `UPDATE audit_chain_heads SET last_hash = decode(repeat('ab', 32), 'hex') WHERE workspace_id = $1`,
		"every row removed and no anchor": `DELETE FROM audit_log WHERE workspace_id = $1`,
		"tail row removed":                `DELETE FROM audit_log` + at + `5`,
	} {
		t.Run(name, func(t *testing.T) {
			ws := chain(t, e, 5)
			e.attack(t, sql, ws)
			e.seed(t, ws, 1, 1)
			rows, _, err := e.sealer(t, 0, clock.System()).SealWorkspace(context.Background(), ws)
			if !errors.Is(err, audit.ErrHeadMismatch) || rows != 0 {
				t.Fatalf("sealed %d rows, err=%v", rows, err)
			}
			if n := e.count(t, `SELECT count(*) FROM audit_log WHERE workspace_id=$1 AND sealed_at IS NULL`, ws); n != 1 {
				t.Fatalf("the new row must stay unsealed, %d unsealed", n)
			}
		})
	}
}
