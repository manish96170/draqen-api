package db

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// routed is the multi_db DB: it picks the Router pool of the placement per transaction (F00 16.1 rule 5, 16.2).
type routed struct {
	r       Router
	mode    Mode
	profile Profile
}

func (d *routed) WithTx(ctx context.Context, o TxOptions, fn func(context.Context, Tx) error) error {
	if o.Placement == nil {
		return ErrNoPlacement
	}
	p := *o.Placement
	if p.Status == tenancy.StatusReadOnly && (!o.ReadOnly || !o.ReadOnlyHint) {
		return tenancy.ErrTenantReadOnly
	}
	role := RoleApp
	if o.System {
		if d.profile != ProfileWorker && d.profile != ProfileScheduler && d.profile != ProfileTest {
			return ErrNoSystemPool
		}
		role = RoleSystem
	}
	sub, err := d.r.For(ctx, p, role)
	if err != nil {
		return err
	}
	o.Placement = nil
	return sub.WithTx(ctx, o, fn)
}

func (d *routed) Read(context.Context, func(context.Context, Querier) error) error {
	return ErrNoPlacement
}

func (d *routed) Close() {}
