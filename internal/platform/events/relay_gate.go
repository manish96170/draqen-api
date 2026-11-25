package events

import (
	"context"
	"fmt"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// roleGate caches a passing check only; a failure is re-checked on the next call, so a corrected role setup needs no restart.
type roleGate struct {
	mu sync.Mutex
	ok bool
}

func (g *roleGate) admit(ctx context.Context, d db.DB, o db.TxOptions) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ok {
		return nil
	}
	o.System, o.ReadOnly = true, true
	if err := d.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error { return CheckRoleContract(ctx, tx) }); err != nil {
		return fmt.Errorf("events: refusing to start: %w", err)
	}
	g.ok = true
	return nil
}
