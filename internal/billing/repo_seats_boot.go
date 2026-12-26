package billing

import (
	"context"
	"errors"
	"fmt"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ErrSeatStoreLogin: the connection does not log in as draqen_worker, so the Postgres seat store must not be wired (B96: the ledger functions are
// executable by the worker role alone). Boot falls back to nothing: it fails closed.
var ErrSeatStoreLogin = errors.New("billing: the seat store needs a pool that logs in as draqen_worker")

const workerLogin = "draqen_worker"

// NewPgSeatStoreChecked is the only boot entry of PgSeatStore: it reads current_user and session_user on q (a connection of the pool that
// will run the seat transactions; check the pool itself, a mixed-login pool is not detected here, the database grants stay the enforcement) and returns the store only when both are draqen_worker. Any other login, or a failed read, is an error.
func NewPgSeatStoreChecked(ctx context.Context, q db.Querier) (PgSeatStore, error) {
	if q == nil {
		return PgSeatStore{}, ErrSeatStoreLogin
	}
	var cur, sess string
	if err := q.QueryRow(ctx, `SELECT current_user::text, session_user::text`).Scan(&cur, &sess); err != nil {
		return PgSeatStore{}, fmt.Errorf("%w: login read failed (%T)", ErrSeatStoreLogin, err)
	}
	if cur != workerLogin || sess != workerLogin {
		return PgSeatStore{}, ErrSeatStoreLogin
	}
	return PgSeatStore{}, nil
}
