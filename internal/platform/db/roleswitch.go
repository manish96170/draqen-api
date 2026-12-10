package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// RoleSwitch is how work moves from the system role to draqen_app after a claim (F00 U60).
//
// SwitchTwoPool is the only supported strategy: the claim is one transaction on the system pool (draqen_system), the work is a SEPARATE
// transaction on the app pool (draqen_app, app.set_context). Nothing depends on session state, so it holds behind the Neon pooler in
// transaction mode and with RDS Proxy. SwitchSetLocalRole (SET LOCAL ROLE draqen_app inside the claim transaction, one connection) is
// named so the choice is explicit, but it is refused: the role contract keeps draqen_system out of draqen_app, so the switch would fail
// with 42501, and widening it is an owner decision that waits for the S4 step 12 pooler measurement.
type RoleSwitch string

const (
	SwitchTwoPool      RoleSwitch = "two-pool"
	SwitchSetLocalRole RoleSwitch = "set-local-role"
)

// ErrRoleSwitchUnsupported: the requested strategy cannot be used under the current role contract.
var ErrRoleSwitchUnsupported = errors.New("db: role switch strategy unsupported")

// Check returns nil for the supported strategy (the zero value means SwitchTwoPool).
func (s RoleSwitch) Check() error {
	switch s {
	case "", SwitchTwoPool:
		return nil
	case SwitchSetLocalRole:
		return fmt.Errorf("%w: %s needs draqen_system to be a member of draqen_app, which the role contract forbids", ErrRoleSwitchUnsupported, s)
	}
	return fmt.Errorf("%w: %q", ErrRoleSwitchUnsupported, string(s))
}

// SystemTx is the transaction shape of a claim: the system pool, no tenant GUCs, no retry (a claim is not idempotent).
func SystemTx(pl *tenancy.Placement) TxOptions {
	return TxOptions{System: true, Retry: 0, Placement: pl}
}

// AppTx is the transaction shape of work done for one workspace: the app pool, app.set_context for ws.
func AppTx(ws uuid.UUID, pl *tenancy.Placement) TxOptions {
	return TxOptions{Workspace: ws, Placement: pl}
}

// RunAsApp runs fn as draqen_app with the workspace context of ws, in its own transaction.
func RunAsApp(ctx context.Context, d DB, ws uuid.UUID, pl *tenancy.Placement, fn func(context.Context, Tx) error) error {
	if ws == uuid.Nil {
		return ErrClaimNoWorkspace
	}
	return d.WithTx(ctx, AppTx(ws, pl), fn)
}
