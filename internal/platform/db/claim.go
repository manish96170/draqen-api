package db

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

var (
	// ErrClaimNoWorkspace: the claimed work names no workspace, so there is no tenant to run it as.
	ErrClaimNoWorkspace = errors.New("db: claimed work has no workspace")
	// ErrClaimConfig: a Claim without Take, Workspace or Run.
	ErrClaimConfig = errors.New("db: claim needs Take, Workspace and Run")
)

const releaseTimeout = 5 * time.Second

// Claim is the two-step claim (F00 U60): Take runs as the system role and learns lifecycle facts only (never tenant payload); Run then
// does the work as draqen_app, in a separate transaction with app.set_context of the claimed workspace. The steps never share a
// transaction or a connection, so the pattern is the same behind a pooler (see RoleSwitch).
type Claim[C any] struct {
	// Take claims one unit as draqen_system. ok=false means nothing to claim. It must not read tenant payload.
	Take func(ctx context.Context, tx Tx) (c C, ok bool, err error)
	// Workspace names the tenant of a claimed unit; uuid.Nil makes Do fail with ErrClaimNoWorkspace after releasing it.
	Workspace func(C) uuid.UUID
	// Run does the work as draqen_app. It may run again on 40001/40P01, so it must be free of external side effects.
	Run func(ctx context.Context, tx Tx, c C) error
	// Release undoes the claim when Run fails, or when Take failed after it had claimed (the commit outcome is unknown). Its ctx is not
	// cancelled with the caller's. Nil means the claim is left to expire (a lease reaper).
	Release   func(ctx context.Context, c C) error
	Placement *tenancy.Placement
	Switch    RoleSwitch
}

// Do runs one claim and, when it claimed something, its work. ran is true when Run was attempted. A Run error comes back after Release;
// a Release error is joined to it.
func (c Claim[C]) Do(ctx context.Context, d DB) (ran bool, err error) {
	if c.Take == nil || c.Workspace == nil || c.Run == nil {
		return false, ErrClaimConfig
	}
	if err := c.Switch.Check(); err != nil {
		return false, err
	}
	var (
		got C
		ok  bool
	)
	err = d.WithTx(ctx, SystemTx(c.Placement), func(ctx context.Context, tx Tx) (e error) {
		var zero C
		got, ok = zero, false
		got, ok, e = c.Take(ctx, tx)
		return e
	})
	if err != nil {
		return false, c.fail(ctx, got, ok, err)
	}
	if !ok {
		return false, nil
	}
	if err := RunAsApp(ctx, d, c.Workspace(got), c.Placement, func(ctx context.Context, tx Tx) error { return c.Run(ctx, tx, got) }); err != nil {
		return !errors.Is(err, ErrClaimNoWorkspace), c.fail(ctx, got, true, err)
	}
	return true, nil
}

func (c Claim[C]) fail(ctx context.Context, got C, claimed bool, err error) error {
	if !claimed || c.Release == nil {
		return err
	}
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer cancel()
	return errors.Join(err, c.Release(rctx, got))
}
