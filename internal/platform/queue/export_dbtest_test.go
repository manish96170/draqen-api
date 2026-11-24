//go:build dbtest

package queue

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ClaimInTx runs the claim inside a transaction the test keeps open, to hold a claim uncommitted.
func (p *PG) ClaimInTx(ctx context.Context, tx db.Tx, queue string) (id uuid.UUID, ok bool, err error) {
	c, ok, _, err := p.claimTx(ctx, tx, queue, p.clk.Now().UTC(), []uuid.UUID{})
	return c.id, ok, err
}
