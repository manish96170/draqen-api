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

// GroupKey returns the advisory-lock key of a group exactly as the claim computes it.
func GroupKey(ctx context.Context, q db.Querier, queue string, ws *uuid.UUID, group string, key *int64) error {
	var w *string
	if ws != nil {
		s := ws.String()
		w = &s
	}
	return rowSQL(ctx, q, "SELECT "+groupKeyExpr, queue, w, group).Scan(key)
}

// ClaimKeepingRelease claims one row (committed) and returns the claim's token and a func that hands that claim back as the claimer
// would, so a test can fire a release late, after the row was re-claimed by someone else.
func (p *PG) ClaimKeepingRelease(ctx context.Context, queue string) (token string, release func(), ok bool, err error) {
	c, ok, err := p.claimOne(ctx, queue)
	return c.token, func() { p.release(c) }, ok, err
}
