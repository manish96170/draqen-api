// Package authzepoch writes and reads the segmented authorization epochs of DEC-2 (data-model/01 3.1.2): roles_epoch (one row per workspace, shared
// by many subjects) and authz_epoch (one row per member). app.set_context returns the pair of the transaction's workspace and user in the same round
// trip; the authorization caches are keyed by that pair, so a bump committed with an access change is seen by the next transaction that starts.
//
// Bumps are lock-order step 7 (data-model/02 3.1): after the domain rows and audit.write, before ops.next_sync_id, the workspace row first and the member
// rows after it, ascending by user. They run on the transaction of db.TxInfo and nowhere else, so the bump commits or rolls back with the access change.
// A transaction that can write never uses the shared authorization caches (TxInfo.Writes): what it loads may be uncommitted.
package authzepoch

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var (
	// ErrNoTxContext: bumps and reads run inside WithTx (the epoch belongs to a transaction); the ctx has no transaction (a pool or a fake is none).
	ErrNoTxContext = errors.New("authzepoch: no transaction context (db.TxInfo)")
	// ErrForeignWorkspace: the transaction was opened for another workspace.
	ErrForeignWorkspace = errors.New("authzepoch: workspace differs from the transaction's workspace")
	// ErrTxMismatch: the querier is not the transaction of the ctx (another transaction, a pool, a decorator that hides the transaction); the bump could commit
	// without the access change it belongs to.
	ErrTxMismatch = errors.New("authzepoch: the querier is not the transaction of the context")
	// ErrNilID: a nil workspace or member id is never an epoch key (the nil subject is the workspace row).
	ErrNilID = errors.New("authzepoch: nil workspace or user id")
	// ErrOutOfOrder: a later call would lock a member row below one this transaction already locked, or the workspace row after member rows. Two
	// transactions doing that in opposite orders can deadlock: collect every affected member and call once.
	ErrOutOfOrder = errors.New("authzepoch: bump out of lock order in this transaction; bump the workspace first and every member in one ascending call")
)

// Change says which epochs one access-changing transaction bumps. Roles covers what many subjects share (roles, role permissions, group definitions,
// the workspace security policy, team structure); Subjects are the members whose own access changed (assignments, group membership, team
// membership, elevations, shares, member role, status, type). A role change sets only Roles; a group membership change sets only Subjects.
type Change struct {
	Roles    bool
	Subjects []uuid.UUID
}

// BatchSize is the number of member rows one statement bumps; larger sets run as several statements in the same ascending order.
const BatchSize = 5000

// The workspace row (roles_epoch) is the row of the nil subject; member rows have the member's user id (data-model 01 3.1.2, migration 20260101000610).
// A row is raised once per transaction: freshRows (order.go) leaves out the rows the current top-level transaction already raised, read from bumped_mark,
// which lives in the row and so is undone with the bump by a rollback to a savepoint (state kept by the caller could not be).
const rolesSQL = `INSERT INTO authz_epochs (workspace_id, subject_id) VALUES ($1::uuid, '00000000-0000-0000-0000-000000000000'::uuid)
 ON CONFLICT (workspace_id, subject_id) DO UPDATE SET authz_epoch = authz_epochs.authz_epoch + 1`

const subjectsSQL = `INSERT INTO authz_epochs (workspace_id, subject_id) SELECT $1::uuid, t.u FROM unnest($2::uuid[]) AS t(u) ORDER BY t.u
 ON CONFLICT (workspace_id, subject_id) DO UPDATE SET authz_epoch = authz_epochs.authz_epoch + 1`

// Bump applies c on q, which must be the transaction of the ctx (db.TxInfo.Q) and the one that holds the access change: a real transaction, the same
// connection (a decorator or a savepoint handle of it is the same transaction), never a pool or another transaction (ErrTxMismatch): the workspace row first,
// then the member rows in ascending order. Each row is raised once per transaction: the database skips a row this transaction already raised, and a call
// that would lock a row below the highest one this transaction raised (or the workspace row after member rows) is refused (ErrOutOfOrder) before it runs
// anything. Both checks read the rows themselves, so they follow a rollback to a savepoint. A member without a row gets one (epoch 1; a missing row
// reads as 0, "not loaded", which no cache stores). An empty Change does nothing.
func Bump(ctx context.Context, q db.Querier, ws uuid.UUID, c Change) error {
	err := checkTx(ctx, q, ws)
	if err != nil {
		return err
	}
	want := slices.Clone(c.Subjects)
	slices.SortFunc(want, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	want = slices.Compact(want)
	if slices.Contains(want, uuid.Nil) {
		return ErrNilID
	}
	if c.Roles {
		want = append([]uuid.UUID{uuid.Nil}, want...)
	}
	if want, err = freshRows(ctx, q, ws, want); err != nil || len(want) == 0 {
		return err
	}
	if want[0] == uuid.Nil {
		if err := exec(ctx, q, rolesSQL, ws); err != nil {
			return err
		}
		want = want[1:]
	}
	for len(want) > 0 {
		n := min(BatchSize, len(want))
		if err := exec(ctx, q, subjectsSQL, ws, want[:n]); err != nil {
			return err
		}
		want = want[n:]
	}
	return nil
}

// BumpRoles is Bump(ctx, q, ws, Change{Roles: true}): a role, permission or group-definition change touches no member row.
func BumpRoles(ctx context.Context, q db.Querier, ws uuid.UUID) error {
	return Bump(ctx, q, ws, Change{Roles: true})
}

// BumpSubjects is Bump(ctx, q, ws, Change{Subjects: users}).
func BumpSubjects(ctx context.Context, q db.Querier, ws uuid.UUID, users ...uuid.UUID) error {
	return Bump(ctx, q, ws, Change{Subjects: users})
}

// checkTx requires a real transaction of this workspace in the ctx (db.TxInfo, put there by WithTx after app.set_context) and q to be that transaction.
func checkTx(ctx context.Context, q db.Querier, ws uuid.UUID) error {
	ti, ok := db.TxInfoFrom(ctx)
	switch {
	case !ok || db.TxOf(ti.Q) == nil || db.TxOf(q) == nil:
		return ErrNoTxContext
	case ws == uuid.Nil:
		return ErrNilID
	case ti.Workspace != ws:
		return ErrForeignWorkspace
	case !db.SameTx(ti.Q, q):
		return ErrTxMismatch
	}
	return nil
}

// exec runs one statement as a one-statement batch, the sanctioned SQL sink of platform code (rawsqllint).
func exec(ctx context.Context, q db.Querier, sql string, args ...any) error {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	br := q.SendBatch(ctx, b)
	_, err := br.Exec()
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	return err
}
